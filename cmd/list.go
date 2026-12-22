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
	listAccount string
	listJSON    bool
	listLimit   int
	listPages   int
)

var listCmd = &cobra.Command{
	Use:   "list <list-url-or-id>",
	Short: "print a list timeline as plain text or JSON",
	Long: `Read one X list's timeline in the same block format as 'xeet read' and
'xeet search'. The target accepts a numeric list id or a list URL
(https://x.com/i/lists/<id>). For the interactive list picker, use
'xeet lists' (the TUI).`,
	Example: `  xeet list 1234567890
  xeet list https://x.com/i/lists/1234567890 --limit 40
  xeet list 1234567890 --json
  xeet list 1234567890 --account @bob`,
	Args: cobra.ExactArgs(1),
	RunE: runList,
}

func init() {
	listCmd.Flags().StringVar(&listAccount, "account", "", "saved account to read with (handle or user id); defaults to the active one")
	listCmd.Flags().BoolVar(&listJSON, "json", false, "emit the posts as JSON instead of text")
	listCmd.Flags().IntVar(&listLimit, "limit", 20, "how many posts to print (1-100)")
	listCmd.Flags().IntVar(&listPages, "pages", 2, "upstream pages one run may fetch (1-5)")
	rootCmd.AddCommand(listCmd)
}

// parseListTarget accepts a bare numeric list id or an x.com/twitter.com list
// URL of the shape /i/lists/<id> or /<handle>/lists/<id>.
func parseListTarget(raw string) (string, error) {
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
	host := strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
	if host != "x.com" && host != "twitter.com" && host != "mobile.x.com" && host != "mobile.twitter.com" {
		return "", fmt.Errorf("%q is not an x.com or twitter.com list URL", raw)
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for i, segment := range segments {
		if segment != "lists" {
			continue
		}
		if i+1 >= len(segments) || !isDigits(segments[i+1]) {
			return "", fmt.Errorf("list URL %q has no numeric id after /lists/", raw)
		}
		return segments[i+1], nil
	}
	return "", fmt.Errorf("list URL %q is missing a /lists/<id> segment", raw)
}

func runList(cmd *cobra.Command, args []string) error {
	listID, err := parseListTarget(args[0])
	if err != nil {
		return err
	}
	if listLimit < 1 || listLimit > 100 {
		return fmt.Errorf("invalid --limit %d (use 1 to 100)", listLimit)
	}
	if listPages < 1 || listPages > 5 {
		return fmt.Errorf("invalid --pages %d (use 1 to 5)", listPages)
	}
	configMgr, err := config.NewConfigManager()
	if err != nil {
		return err
	}
	selector, err := accountSelectorFrom(cmd, listAccount)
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
	page, err := collectPages(ctx, func(ctx context.Context, cursor string, count int) (*api.TimelinePage, error) {
		return client.FetchListTimeline(ctx, listID, cursor, count)
	}, listLimit, listPages)
	if client.ApplyRefreshedQueryIDs(cfg) {
		_ = configMgr.SaveQueryIDs(cfg)
	}
	if err != nil {
		return err
	}
	if listJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(page)
	}
	out := cmd.OutOrStdout()
	if len(page.Posts) == 0 {
		fmt.Fprintln(out, "no posts returned for this list")
		return nil
	}
	for _, post := range page.Posts {
		printPostText(out, post, 0, "")
	}
	if page.Cursor != "" {
		fmt.Fprintln(out, "more posts available: raise --limit (up to 100) or --pages (up to 5)")
	}
	return nil
}
