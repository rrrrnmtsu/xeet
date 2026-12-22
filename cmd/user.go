package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/melqtx/xeet/pkg/api"
	"github.com/melqtx/xeet/pkg/config"

	"github.com/spf13/cobra"
)

var (
	userAccount string
	userJSON    bool
	userLimit   int
	userPages   int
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
	userCmd.Flags().IntVar(&userPages, "pages", 2, "upstream pages one run may fetch (1-5)")
	rootCmd.AddCommand(userCmd)
}

// parseHandleTarget delegates to the shared parser so the CLI and MCP
// accept the same handle shapes.
func parseHandleTarget(raw string) (string, error) {
	return api.ParseHandleTarget(raw)
}

func runUser(cmd *cobra.Command, args []string) error {
	handle, err := parseHandleTarget(args[0])
	if err != nil {
		return err
	}
	if userLimit < 1 || userLimit > 100 {
		return fmt.Errorf("invalid --limit %d (use 1 to 100)", userLimit)
	}
	if userPages < 1 || userPages > 5 {
		return fmt.Errorf("invalid --pages %d (use 1 to 5)", userPages)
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
		page, err = fetchUserPosts(ctx, client, profile, userLimit, userPages)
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

func fetchUserPosts(ctx context.Context, client *api.WebClient, user *api.User, limit, pages int) (*api.TimelinePage, error) {
	results := &api.TimelinePage{}
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < pages && len(results.Posts) < limit; page++ {
		result, err := client.FetchUserPosts(ctx, user, cursor, 40)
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
