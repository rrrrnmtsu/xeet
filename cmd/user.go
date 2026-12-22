package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/melqtx/xeet/pkg/api"
	"github.com/melqtx/xeet/pkg/config"

	"github.com/spf13/cobra"
)

var (
	userAccount string
	userJSON    bool
	userLimit   int
)

var userCmd = &cobra.Command{
	Use:   "user <@handle|profile-url>",
	Short: "print a profile and its recent posts as plain text or JSON",
	Long: `Resolve an X profile by @handle (or a profile URL) and print the profile
summary followed by its recent original posts, in the same block format as
'xeet read' and 'xeet search'.

X's per-operation query ids are discovered from the site when absent; on
accounts whose pages no longer expose them, pass XEET_USERBYSCREENNAME_QID /
XEET_USERTWEETS_QID or refresh the config with 'xeet discover-qids'.`,
	Example: `  xeet user @alice
  xeet user alice --limit 40
  xeet user "https://x.com/alice" --json
  xeet user @alice --account @bob`,
	Args: cobra.ExactArgs(1),
	RunE: runUser,
}

func init() {
	userCmd.Flags().StringVar(&userAccount, "account", "", "saved account to read with (handle or user id); defaults to the active one")
	userCmd.Flags().BoolVar(&userJSON, "json", false, "emit the profile and posts as JSON instead of text")
	userCmd.Flags().IntVar(&userLimit, "limit", 20, "how many recent posts to print (1-100)")
	rootCmd.AddCommand(userCmd)
}

// parseHandleTarget accepts an @handle, a bare handle, or an x.com profile
// URL, and returns the screen name.
func parseHandleTarget(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("handle is required")
	}
	if strings.Contains(raw, "://") || strings.Contains(raw, "x.com/") || strings.Contains(raw, "twitter.com/") {
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		parsed, err := url.Parse(raw)
		if err != nil {
			return "", fmt.Errorf("parse %q: %w", raw, err)
		}
		host := strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
		if host != "x.com" && host != "twitter.com" && host != "mobile.x.com" && host != "mobile.twitter.com" {
			return "", fmt.Errorf("%q is not an x.com or twitter.com profile URL", raw)
		}
		segments := strings.FieldsFunc(parsed.Path, func(r rune) bool { return r == '/' })
		for _, segment := range segments {
			if segment == "i" || segment == "home" || segment == "search" || segment == "intent" {
				break
			}
			if segment != "" {
				return strings.TrimPrefix(segment, "@"), nil
			}
		}
		return "", fmt.Errorf("profile URL %q has no handle", raw)
	}
	handle := strings.TrimPrefix(raw, "@")
	if handle == "" {
		return "", fmt.Errorf("handle is required")
	}
	return handle, nil
}

func runUser(cmd *cobra.Command, args []string) error {
	handle, err := parseHandleTarget(args[0])
	if err != nil {
		return err
	}
	if userLimit < 1 || userLimit > 100 {
		return fmt.Errorf("invalid --limit %d (use 1 to 100)", userLimit)
	}
	configMgr, err := config.NewConfigManager()
	if err != nil {
		return err
	}
	selector, err := accountSelectorFrom(cmd, userAccount)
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
	profile, err := client.FetchUserByScreenName(ctx, handle)
	if err == nil {
		var page *api.TimelinePage
		page, err = fetchUserPosts(ctx, client, profile.ID, userLimit)
		if err == nil {
			if client.ApplyRefreshedQueryIDs(cfg) {
				_ = configMgr.SaveQueryIDs(cfg)
			}
			return printUser(cmd, profile, page)
		}
	}
	if client.ApplyRefreshedQueryIDs(cfg) {
		_ = configMgr.SaveQueryIDs(cfg)
	}
	return err
}

func fetchUserPosts(ctx context.Context, client *api.WebClient, userID string, limit int) (*api.TimelinePage, error) {
	results := &api.TimelinePage{}
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < 2 && len(results.Posts) < limit; page++ {
		result, err := client.FetchUserTweets(ctx, userID, cursor, 40)
		if err != nil {
			return nil, err
		}
		for _, post := range result.Posts {
			if seen[post.ID] {
				continue
			}
			seen[post.ID] = true
			if len(results.Posts) >= limit {
				break
			}
			results.Posts = append(results.Posts, post)
		}
		cursor = result.Cursor
		if cursor == "" {
			break
		}
	}
	results.Cursor = cursor
	return results, nil
}

func printUser(cmd *cobra.Command, profile *api.User, page *api.TimelinePage) error {
	if userJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(map[string]any{"user": profile, "posts": page.Posts, "cursor": page.Cursor})
	}
	out := cmd.OutOrStdout()
	badge := ""
	if profile.Verified {
		badge = " ✓"
	}
	fmt.Fprintf(out, "%s (@%s)%s · https://x.com/%s\n", profile.Name, profile.Handle, badge, profile.Handle)
	if profile.Bio != "" {
		for _, line := range strings.Split(profile.Bio, "\n") {
			fmt.Fprintf(out, "  %s\n", strings.TrimSpace(line))
		}
	}
	fmt.Fprintf(out, "  %d followers · %d following · %d posts", profile.Followers, profile.Following, profile.Tweets)
	if profile.Location != "" {
		fmt.Fprintf(out, " · %s", profile.Location)
	}
	if profile.Website != "" {
		fmt.Fprintf(out, "\n  %s", profile.Website)
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out)
	if len(page.Posts) == 0 {
		fmt.Fprintln(out, "no recent posts returned")
		return nil
	}
	for _, post := range page.Posts {
		printPostText(out, post, 0, "")
	}
	if page.Cursor != "" {
		fmt.Fprintln(out, "more posts available: raise --limit (up to 100)")
	}
	return nil
}
