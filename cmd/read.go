package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/melqtx/xeet/pkg/api"
	"github.com/melqtx/xeet/pkg/config"

	"github.com/spf13/cobra"
)

var (
	readAccount     string
	readJSON        bool
	readPages       int
	readNoReplies   bool
	readNoAncestors bool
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
	readCmd.Flags().BoolVar(&readNoAncestors, "no-ancestors", false, "skip backfilling the parent chain when X omits it")
	rootCmd.AddCommand(readCmd)
}

// parseStatusTarget delegates to the api parser so the CLI and the MCP tool
// accept exactly the same URL shapes.
func parseStatusTarget(raw string) (string, error) {
	return api.ParseStatusTarget(raw)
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
	// When X returned a reply without its parent chain, walk the InReplyToID
	// links so the context is still shown; --no-ancestors skips the extra
	// requests.
	if !readNoAncestors && len(conversation.Ancestors) == 0 &&
		len(conversation.Posts) > 0 && conversation.Posts[0].InReplyToID != "" {
		conversation.Ancestors = client.FetchAncestors(ctx, conversation.Posts[0].TimelinePost, 3)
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
	// Ancestors first: a shared URL is often a reply, and the post only reads
	// correctly under the chain it answers.
	for _, ancestor := range conversation.Ancestors {
		printPostText(out, ancestor.TimelinePost, 0, "↰ ")
	}
	for _, post := range conversation.Posts {
		marker := ""
		if post.Depth > 0 {
			marker = "↳ "
		}
		printPostText(out, post.TimelinePost, post.Depth, marker)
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
// line, the text, engagement, and media links. marker prefixes the header for
// posts outside the plain reply tree (↳ replies, ↰ ancestor context).
func printPostText(out interface{ Write([]byte) (int, error) }, post api.TimelinePost, depth int, marker string) {
	indent := strings.Repeat("  ", depth)
	header := fmt.Sprintf("%s (@%s) · %s · https://x.com/%s/status/%s",
		displayNameOrSomeone(post), post.Handle, stamp(post.CreatedAt), post.Handle, post.ID)
	header = indent + marker + header
	fmt.Fprintln(out, header)
	text := post.Text
	if len(post.Media) > 0 {
		text = stripTrailingMediaShortLink(text)
	}
	if strings.TrimSpace(text) != "" {
		for _, line := range strings.Split(text, "\n") {
			line = strings.Join(strings.Fields(line), " ")
			if line == "" {
				fmt.Fprintln(out)
				continue
			}
			fmt.Fprintln(out, indent+"  "+expandLinks(line, post.Links))
		}
	}
	if post.Quoted != nil {
		quotedText := strings.Join(strings.Fields(post.Quoted.Text), " ")
		fmt.Fprintf(out, "%s  ↪ quoting @%s: %s\n", indent, post.Quoted.Handle, quotedText)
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

// stripTrailingMediaShortLink drops the t.co attachment link X appends to a
// post's text: media is printed as its own lines. x-web posts carry no entity
// mapping for that shortening, so the trailing-link shape is the only signal.
func stripTrailingMediaShortLink(text string) string {
	trimmed := strings.TrimRight(text, " \t\n")
	if index := strings.LastIndex(trimmed, " https://t.co/"); index >= 0 && !strings.Contains(trimmed[index+1:], " ") {
		return strings.TrimRight(trimmed[:index], " \t\n")
	}
	if strings.HasPrefix(trimmed, "https://t.co/") && !strings.Contains(trimmed, " ") {
		return ""
	}
	return text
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
