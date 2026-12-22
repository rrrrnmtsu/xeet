package cmd

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/melqtx/xeet/pkg/api"
	"github.com/melqtx/xeet/pkg/config"

	"github.com/spf13/cobra"
)

var (
	bookmarksAccount string
	bookmarksJSON    bool
	bookmarksLimit   int
	bookmarksPages   int
)

var bookmarksCmd = &cobra.Command{
	Use:   "bookmarks",
	Short: "print your bookmarks as plain text or JSON",
	Long: `List the saved account's bookmarks, newest first, in the same block format
as 'xeet read' and 'xeet search'. The interactive version lives in the TUI
('xeet timeline --bookmarks'); this is the one-shot path for scripts and
agents.`,
	Example: `  xeet bookmarks
  xeet bookmarks --limit 50
  xeet bookmarks --json
  xeet bookmarks --account @bob`,
	Args: cobra.NoArgs,
	RunE: runBookmarks,
}

func init() {
	bookmarksCmd.Flags().StringVar(&bookmarksAccount, "account", "", "saved account whose bookmarks to read (handle or user id); defaults to the active one")
	bookmarksCmd.Flags().BoolVar(&bookmarksJSON, "json", false, "emit the posts as JSON instead of text")
	bookmarksCmd.Flags().IntVar(&bookmarksLimit, "limit", 20, "how many bookmarks to print (1-100)")
	bookmarksCmd.Flags().IntVar(&bookmarksPages, "pages", 2, "upstream pages one run may fetch (1-5)")
	rootCmd.AddCommand(bookmarksCmd)
}

func runBookmarks(cmd *cobra.Command, args []string) error {
	if bookmarksLimit < 1 || bookmarksLimit > 100 {
		return fmt.Errorf("invalid --limit %d (use 1 to 100)", bookmarksLimit)
	}
	if bookmarksPages < 1 || bookmarksPages > 5 {
		return fmt.Errorf("invalid --pages %d (use 1 to 5)", bookmarksPages)
	}
	configMgr, err := config.NewConfigManager()
	if err != nil {
		return err
	}
	selector, err := accountSelectorFrom(cmd, bookmarksAccount)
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
		return client.FetchBookmarks(ctx, cursor, count)
	}, bookmarksLimit, bookmarksPages)
	if client.ApplyRefreshedQueryIDs(cfg) {
		_ = configMgr.SaveQueryIDs(cfg)
	}
	if err != nil {
		return err
	}
	if bookmarksJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(page)
	}
	out := cmd.OutOrStdout()
	if len(page.Posts) == 0 {
		fmt.Fprintln(out, "no bookmarks returned")
		return nil
	}
	for _, post := range page.Posts {
		printPostText(out, post, 0, "")
	}
	if page.Cursor != "" {
		fmt.Fprintln(out, "more bookmarks available: raise --limit (up to 100) or --pages (up to 5)")
	}
	return nil
}
