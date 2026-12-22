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
	searchAccount string
	searchJSON    bool
	searchLimit   int
	searchPages   int
	searchLatest  bool
)

var searchCmd = &cobra.Command{
	Use:   "search <query>",
	Short: "print search results as plain text or JSON",
	Long: `Run one search through X's internal endpoint and print the results the way
agents read them: one block per post with a citable header, the text,
engagement, and media links. This is the one-shot path for research questions;
the interactive search lives inside 'xeet timeline' (press /).

Continuation pages are followed automatically until --limit posts have been
collected, bounded by --pages, so "give me 50 posts" is one command rather
than a cursor dance.`,
	Example: `  xeet search "go bubbletea"
  xeet search "from:alice tui" --limit 40
  xeet search "bubbletea" --latest      # chronological instead of Top ranking
  xeet search "bubbletea" --json
  xeet search "rust" --account @bob`,
	Args: cobra.ExactArgs(1),
	RunE: runSearch,
}

func init() {
	searchCmd.Flags().StringVar(&searchAccount, "account", "", "saved account to search with (handle or user id); defaults to the active one")
	searchCmd.Flags().BoolVar(&searchJSON, "json", false, "emit the results as JSON instead of text")
	searchCmd.Flags().IntVar(&searchLimit, "limit", 20, "how many results to collect (1-100)")
	searchCmd.Flags().IntVar(&searchPages, "pages", 2, "upstream pages one run may fetch (1-5)")
	searchCmd.Flags().BoolVar(&searchLatest, "latest", false, "use X's Latest (chronological) ranking instead of Top")
	rootCmd.AddCommand(searchCmd)
}

func runSearch(cmd *cobra.Command, args []string) error {
	query := strings.TrimSpace(args[0])
	if query == "" {
		return fmt.Errorf("search query is empty")
	}
	if searchLimit < 1 || searchLimit > 100 {
		return fmt.Errorf("invalid --limit %d (use 1 to 100)", searchLimit)
	}
	if searchPages < 1 || searchPages > 5 {
		return fmt.Errorf("invalid --pages %d (use 1 to 5)", searchPages)
	}
	configMgr, err := config.NewConfigManager()
	if err != nil {
		return err
	}
	selector, err := accountSelectorFrom(cmd, searchAccount)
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
	page, err := searchUpTo(ctx, client, query, searchLimit, searchPages, searchLatest)
	if client.ApplyRefreshedQueryIDs(cfg) {
		_ = configMgr.SaveQueryIDs(cfg)
	}
	if err != nil {
		return err
	}
	if searchJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(page)
	}
	out := cmd.OutOrStdout()
	if len(page.Posts) == 0 {
		fmt.Fprintln(out, "no posts matched")
		return nil
	}
	for _, post := range page.Posts {
		printPostText(out, post, 0, "")
	}
	if page.Cursor != "" {
		fmt.Fprintf(out, "more results available: raise --limit (up to 100) or --pages (up to 5)\n")
	}
	return nil
}

// searchClient is the part of WebClient searchUpTo needs, so tests can drive
// the cursor walk with canned responses.
type searchClient interface {
	FetchSearchTimeline(ctx context.Context, query, cursor string, count int) (*api.TimelinePage, error)
	FetchSearchLatest(ctx context.Context, query, cursor string, count int) (*api.TimelinePage, error)
}

// timelineFetcher fetches one page of a paged timeline.
type timelineFetcher func(ctx context.Context, cursor string, count int) (*api.TimelinePage, error)

// collectPages walks a cursor until limit posts are collected or the page
// budget runs out, deduplicating repeats. X may return fewer posts than asked
// even when more exist; the returned Cursor lets the caller say so.
func collectPages(ctx context.Context, fetch timelineFetcher, limit, pages int) (*api.TimelinePage, error) {
	results := &api.TimelinePage{}
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < pages && len(results.Posts) < limit; page++ {
		result, err := fetch(ctx, cursor, 40)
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

// searchUpTo collects posts until the limit, following SearchTimeline's
// cursor while the page budget lasts.
func searchUpTo(ctx context.Context, client searchClient, query string, limit, pages int, latest bool) (*api.TimelinePage, error) {
	fetch := func(ctx context.Context, cursor string, count int) (*api.TimelinePage, error) {
		if latest {
			return client.FetchSearchLatest(ctx, query, cursor, count)
		}
		return client.FetchSearchTimeline(ctx, query, cursor, count)
	}
	return collectPages(ctx, fetch, limit, pages)
}
