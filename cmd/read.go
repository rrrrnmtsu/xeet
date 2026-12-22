package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/melqtx/xeet/pkg/api"
	"github.com/melqtx/xeet/pkg/config"

	"github.com/spf13/cobra"
)

var (
	readAccount   string
	readJSON      bool
	readPages     int
	readNoReplies bool
)

var readCmd = &cobra.Command{
	Use:   "read <post-url-or-id>",
	Short: "print a post and its replies as plain text or JSON",
	Long: `Fetch one post through the same internal endpoints the TUI uses, and print
it for scripts and agents: the focal post with its metadata, media links, and
engagement, followed by the replies X returns for it.

The target accepts a full status URL (x.com or twitter.com, with or without
the https:// prefix, query strings tolerated) or a bare numeric post id.
--pages follows TweetDetail continuation pages, so a busy thread can be read
past the first batch of replies.`,
	Example: `  xeet read https://x.com/alice/status/1234567890
  xeet read 1234567890
  xeet read "https://x.com/alice/status/123" --pages 3
  xeet read https://x.com/alice/status/123 --json        # machine output
  xeet read https://x.com/alice/status/123 --account @bob`,
	Args: cobra.ExactArgs(1),
	RunE: runRead,
}

func init() {
	readCmd.Flags().StringVar(&readAccount, "account", "", "saved account to read with (handle or user id); defaults to the active one")
	readCmd.Flags().BoolVar(&readJSON, "json", false, "emit the conversation as JSON instead of text")
	readCmd.Flags().IntVar(&readPages, "pages", 1, "how many TweetDetail pages to fetch (1-5)")
	readCmd.Flags().BoolVar(&readNoReplies, "no-replies", false, "print only the focal post")
	rootCmd.AddCommand(readCmd)
}

// parseStatusTarget accepts a bare id or a status URL in the shapes the web
// app and share sheets produce, and returns just the numeric id.
func parseStatusTarget(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if isDigits(raw) {
		return raw, nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse %q: %w", raw, err)
	}
	host := strings.ToLower(parsed.Hostname())
	host = strings.TrimPrefix(host, "www.")
	if host != "x.com" && host != "twitter.com" && host != "mobile.x.com" && host != "mobile.twitter.com" {
		return "", fmt.Errorf("%q is not an x.com or twitter.com status URL", raw)
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for i, segment := range segments {
		if segment != "status" && segment != "statuses" {
			continue
		}
		if i+1 >= len(segments) {
			return "", fmt.Errorf("status URL %q has no post id after /status", raw)
		}
		id := segments[i+1]
		if !isDigits(id) {
			return "", fmt.Errorf("status URL %q has a non-numeric post id %q", raw, id)
		}
		return id, nil
	}
	return "", fmt.Errorf("status URL %q is missing a /status/<id> segment", raw)
}

func runRead(cmd *cobra.Command, args []string) error {
	id, err := parseStatusTarget(args[0])
	if err != nil {
		return err
	}
	if readPages < 1 || readPages > 5 {
		return fmt.Errorf("invalid --pages %d (use 1 to 5)", readPages)
	}
	configMgr, err := config.NewConfigManager()
	if err != nil {
		return err
	}
	selector, err := accountSelectorFrom(cmd, readAccount)
	if err != nil {
		return err
	}
	cfg, err := loadAccountSelection(configMgr, selector)
	if err != nil {
		return err
	}
	if cfg.AuthToken == "" {
		return fmt.Errorf("run 'xeet auth' first")
	}

	ctx := cmd.Context()
	client := api.NewWebClient(cfg)
	conversation, err := fetchConversation(ctx, client, id, readPages)
	if client.ApplyRefreshedQueryIDs(cfg) {
		_ = configMgr.SaveQueryIDs(cfg)
	}
	if err != nil {
		return err
	}
	if readNoReplies && len(conversation.Posts) > 0 {
		conversation.Posts = conversation.Posts[:1]
		conversation.Unresolved = nil
		conversation.Cursor = ""
	}
	if readJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(conversation)
	}
	out := cmd.OutOrStdout()
	if len(conversation.Posts) == 0 {
		fmt.Fprintln(out, "the post is gone, private, or the id is wrong")
		return nil
	}
	for _, post := range conversation.Posts {
		printPostText(out, post.TimelinePost, post.Depth)
	}
	if conversation.Cursor != "" {
		fmt.Fprintf(out, "\nmore replies available: fetch again with --pages %d (or use --json and the cursor)\n", readPages+1)
	}
	return nil
}

// tweetDetailClient is the part of WebClient fetchConversation needs, so
// tests can drive the page walk with canned responses.
type tweetDetailClient interface {
	FetchTweetDetail(ctx context.Context, tweetID, cursor string, count int) (*api.ConversationPage, error)
}

// fetchConversation walks TweetDetail continuation pages into one ordered
// conversation, deduplicating repeats the way the TUI's thread loader does.
func fetchConversation(ctx context.Context, client tweetDetailClient, tweetID string, pages int) (*api.ConversationPage, error) {
	conversation := &api.ConversationPage{}
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < pages; page++ {
		result, err := client.FetchTweetDetail(ctx, tweetID, cursor, 40)
		if err != nil {
			return nil, err
		}
		for _, post := range result.Posts {
			if seen[post.ID] {
				continue
			}
			seen[post.ID] = true
			conversation.Posts = append(conversation.Posts, post)
		}
		conversation.Unresolved = append(conversation.Unresolved, result.Unresolved...)
		cursor = result.Cursor
		if cursor == "" {
			break
		}
	}
	return conversation, nil
}

// printPostText renders one post as an agent-friendly block: a citable header
// line, the text, engagement, and media links.
func printPostText(out interface{ Write([]byte) (int, error) }, post api.TimelinePost, depth int) {
	indent := strings.Repeat("  ", depth)
	header := fmt.Sprintf("%s%s (@%s) · %s · https://x.com/%s/status/%s",
		indent, displayNameOrSomeone(post), post.Handle, stamp(post.CreatedAt), post.Handle, post.ID)
	if depth > 0 {
		header = indent + "↳ " + strings.TrimSpace(header)
	}
	fmt.Fprintln(out, header)
	if strings.TrimSpace(post.Text) != "" {
		for _, line := range strings.Split(post.Text, "\n") {
			line = strings.Join(strings.Fields(line), " ")
			if line == "" {
				fmt.Fprintln(out)
				continue
			}
			fmt.Fprintln(out, indent+"  "+expandLinks(line, post.Links))
		}
	}
	for _, media := range post.Media {
		label := media.Type
		if label == "" {
			label = "media"
		}
		if media.AltText != "" {
			fmt.Fprintf(out, "%s  [%s %s — alt: %s]\n", indent, label, media.URL, media.AltText)
			continue
		}
		fmt.Fprintf(out, "%s  [%s %s]\n", indent, label, media.URL)
	}
	if post.EngagementKnown {
		fmt.Fprintf(out, "%s  ♡ %d · %d reposts · %d replies",
			indent, post.LikeCount, post.RepostCount, post.ReplyCount)
		if post.ViewCount != "" {
			fmt.Fprintf(out, " · %s views", post.ViewCount)
		}
		fmt.Fprintln(out)
	}
	fmt.Fprintln(out)
}

// expandLinks rewrites the t.co shortenings X puts in post text: ordinary
// links become their real destinations, and attachment shortenings vanish
// because the attachments are listed on their own lines.
func expandLinks(line string, links []api.TimelineLink) string {
	for _, link := range links {
		if link.Short == "" || !strings.Contains(line, link.Short) {
			continue
		}
		if link.Media || link.Expanded == "" {
			line = strings.ReplaceAll(line, link.Short, "")
		} else {
			line = strings.ReplaceAll(line, link.Short, link.Expanded)
		}
	}
	return strings.TrimSpace(line)
}

func displayNameOrSomeone(post api.TimelinePost) string {
	if post.AuthorName == "" {
		return "someone"
	}
	return post.AuthorName
}

// stamp formats an absolute timestamp: agents cite threads across days, so a
// relative "2h ago" would be stale the moment the output is saved.
func stamp(at time.Time) string {
	if at.IsZero() {
		return "?"
	}
	return at.Format("2006-01-02 15:04")
}
