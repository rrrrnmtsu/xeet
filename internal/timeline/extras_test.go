package timeline

import (
	"strings"
	"testing"

	"github.com/melqtx/xeet/pkg/api"

	tea "github.com/charmbracelet/bubbletea"
)

func TestColumnManagerUndoRestoresDeletedColumn(t *testing.T) {
	m := columnManager(t,
		ColumnSpec{Kind: FeedForYou}, ColumnSpec{Kind: FeedFollowing}, ColumnSpec{Kind: FeedBookmarks})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	if len(m.columns) != 2 || m.columns[0].feed != FeedForYou || m.columns[1].feed != FeedBookmarks {
		t.Fatalf("delete: %+v", m.columns)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	if len(m.columns) != 3 || m.columns[1].feed != FeedFollowing {
		t.Fatalf("undo did not restore at the old index: %+v", m.columns)
	}
	if m.colSel != 1 {
		t.Fatalf("undo left the cursor on %d", m.colSel)
	}
	// A second undo has nothing left to restore.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	if len(m.columns) != 3 || !strings.Contains(m.toast, "nothing to undo") {
		t.Fatalf("second undo: %d columns, toast=%q", len(m.columns), m.toast)
	}
}

func TestThreadOpensParentAsNewRoot(t *testing.T) {
	m := NewWithImageMode("off")
	m.width, m.height = 100, 30
	m.cur().loading = false
	m.cur().posts = []api.TimelinePost{{ID: "focal", Handle: "alice", Text: "reply"}}
	m.syncViewport()
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = update(t, m, threadMsg{rootID: "focal", seq: m.cur().threadSeq, colID: m.cur().id,
		page: &api.ConversationPage{
			Posts: []api.ConversationPost{{TimelinePost: api.TimelinePost{ID: "focal", Text: "reply"}, Depth: 0}},
			Ancestors: []api.ConversationPost{
				{TimelinePost: api.TimelinePost{ID: "root", Handle: "carol", Text: "root"}, Depth: -2},
				{TimelinePost: api.TimelinePost{ID: "parent", Handle: "dave", Text: "parent"}, Depth: -1},
			},
		}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	if m.cur().threadRootID != "parent" {
		t.Fatalf("root = %q, want the nearest ancestor", m.cur().threadRootID)
	}
	if len(m.cur().threadAncestors) != 1 || m.cur().threadAncestors[0].ID != "root" {
		t.Fatalf("grandparents should carry over as context: %+v", m.cur().threadAncestors)
	}
	if len(m.cur().threadPosts) != 1 || m.cur().threadPosts[0].ID != "parent" {
		t.Fatalf("seeded posts = %+v", m.cur().threadPosts)
	}
	// The thread menu offers the parent jump while ancestors remain.
	m.cur().threadRootID = "parent"
	m.menuItems = m.contextMenuItems()
	if m.menuItems[0].label != "open parent thread" {
		t.Fatalf("menu first item = %q", m.menuItems[0].label)
	}
}

func TestHelpScrollsOnShortTerminal(t *testing.T) {
	m := NewWithImageMode("off")
	m.width, m.height = 80, 26
	m.help = true
	if m.helpMaxScroll() == 0 {
		t.Fatal("full help at 26 rows should need scrolling")
	}
	first := m.View()
	if !strings.Contains(first, "1-") || !strings.Contains(first, "j/k scroll") {
		t.Fatalf("scroll footer missing:\n%s", first)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if m.helpScroll != 2 {
		t.Fatalf("helpScroll = %d", m.helpScroll)
	}
	scrolled := m.View()
	if scrolled == first {
		t.Fatal("scrolling did not change the view")
	}
	// Closing resets the scroll.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.help || m.helpScroll != 0 {
		t.Fatalf("help=%v scroll=%d after close", m.help, m.helpScroll)
	}
}

func TestSelectedPostFetchesLargeDirectly(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	t.Setenv("TERM", "xterm-ghostty")
	t.Setenv("TMUX", "")
	t.Setenv("ZELLIJ", "")
	m := NewWithImageMode("native")
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 3)
	m.cur().posts[0].Media = []api.TimelineMedia{{URL: "https://pbs.twimg.com/media/x.jpg", Type: "photo"}}
	m.cur().posts[0].MediaCount = 1
	m.syncViewport()
	m.requestPreviews()
	state, ok := m.previews[m.cur().posts[0].ID]
	if !ok || !state.loading || state.variant != "large" {
		t.Fatalf("selected post should request large directly: %+v", state)
	}
}

func TestSearchLatestPersistsInCanonicalSpecs(t *testing.T) {
	var saved [][]string
	original := saveColumnsLayout
	saveColumnsLayout = func(specs []string) error {
		saved = append(saved, specs)
		return nil
	}
	t.Cleanup(func() { saveColumnsLayout = original })
	m := columnManager(t,
		ColumnSpec{Kind: FeedForYou},
		ColumnSpec{Kind: FeedSearch, Query: "golang", Latest: true},
		ColumnSpec{Kind: FeedSearch, Query: "zig"})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	if len(saved) != 1 {
		t.Fatalf("saved = %v", saved)
	}
	want := []string{"foryou", "search-latest:golang", "search:zig"}
	for i, w := range want {
		if saved[0][i] != w {
			t.Fatalf("saved[%d]=%q, want %q", i, saved[0][i], w)
		}
	}
	// The spec round-trips into columns: configureColumns restores Latest.
	m2 := New()
	m2.configureColumns([]ColumnSpec{{Kind: FeedSearch, Query: "golang", Latest: true}})
	if !m2.columns[0].searchLatest {
		t.Fatal("configureColumns dropped the Latest flag")
	}
}

func TestCopyPostTextKeyReportsWhenClipboardUnavailable(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 3)
	m.clipboardOK = false
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'C'}})
	if m.toastKind != toastError || !strings.Contains(m.toast, "clipboard") {
		t.Fatalf("C key did not reach copySelectedText: kind=%v toast=%q", m.toastKind, m.toast)
	}
}
