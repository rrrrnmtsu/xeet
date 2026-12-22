package timeline

import (
	"strings"
	"testing"

	"github.com/melqtx/xeet/pkg/api"
	"github.com/melqtx/xeet/pkg/config"

	tea "github.com/charmbracelet/bubbletea"
)

func columnManager(t *testing.T, specs ...ColumnSpec) Model {
	t.Helper()
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	parsed := specs
	if len(parsed) == 0 {
		parsed = []ColumnSpec{{Kind: FeedForYou}}
	}
	m.configureColumns(parsed)
	return update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
}

func TestColumnManagerOpensAndExitsOnFocus(t *testing.T) {
	m := New()
	m.configureColumns([]ColumnSpec{{Kind: FeedForYou}, {Kind: FeedFollowing}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != 1 {
		t.Fatal("setup: focus should be on the second column")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	if m.mode != modeColumns || m.colSel != 1 {
		t.Fatalf("mode=%d colSel=%d", m.mode, m.colSel)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEscape})
	if m.mode != modeFeed || m.focus != 1 {
		t.Fatalf("exit: mode=%d focus=%d (cursor stayed with the managed column)", m.mode, m.focus)
	}
}

func TestColumnManagerMovesAndDeletes(t *testing.T) {
	m := columnManager(t,
		ColumnSpec{Kind: FeedForYou}, ColumnSpec{Kind: FeedFollowing}, ColumnSpec{Kind: FeedBookmarks})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	if m.columns[0].feed != FeedFollowing || m.colSel != 1 {
		t.Fatalf("move right: cols=%+v colSel=%d", m.columns, m.colSel)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if m.colSel != 0 {
		t.Fatalf("move left overshot: colSel=%d", m.colSel)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	if len(m.columns) != 2 || m.columns[0].feed != FeedFollowing {
		t.Fatalf("delete: %d columns", len(m.columns))
	}
	// The last column cannot be deleted.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	if len(m.columns) != 1 {
		t.Fatalf("delete kept going past one column: %d", len(m.columns))
	}
	if m.toast == "" {
		t.Fatal("deleting the last column gave no feedback")
	}
}

func TestColumnManagerAddsPlainFeeds(t *testing.T) {
	m := columnManager(t)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	if !m.colmanAdding {
		t.Fatal("a did not open the kind picker")
	}
	// Enter on "following" appends the column and kicks off its first fetch.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.columns) != 2 || m.columns[1].feed != FeedFollowing {
		t.Fatalf("add: %d columns, second feed %d", len(m.columns), m.columns[1].feed)
	}
	if m.mode != modeColumns || m.colSel != 1 {
		t.Fatalf("after add: mode=%d colSel=%d", m.mode, m.colSel)
	}
	// The picker caps the layout at four.
	for i := 0; i < 4; i++ {
		m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
		m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	}
	if len(m.columns) != 4 || m.toast == "" {
		t.Fatalf("cap: %d columns, toast=%q", len(m.columns), m.toast)
	}
}

func TestColumnManagerAddSearchFlow(t *testing.T) {
	m := columnManager(t)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'4'}})
	if m.mode != modeSearch || !m.colmanPendingAdd {
		t.Fatalf("add-search entry: mode=%d pending=%v", m.mode, m.colmanPendingAdd)
	}
	m.searchInput.SetValue("cats")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != modeColumns || len(m.columns) != 2 {
		t.Fatalf("after search add: mode=%d columns=%d", m.mode, len(m.columns))
	}
	c := m.columns[1]
	if c.feed != FeedSearch || c.searchQuery != "cats" {
		t.Fatalf("added column %+v", c)
	}
	if !strings.Contains(m.View(), "search: cats") {
		t.Fatal("manager does not show the new search column")
	}
	// Escaping the search input backs out to the manager without adding.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'4'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != modeColumns || len(m.columns) != 2 || m.colmanPendingAdd {
		t.Fatalf("cancelled add-search: mode=%d columns=%d pending=%v", m.mode, len(m.columns), m.colmanPendingAdd)
	}
}

func TestColumnManagerAddListFlow(t *testing.T) {
	m := columnManager(t)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'5'}})
	if m.mode != modeListPicker || !m.colmanPendingAdd {
		t.Fatalf("add-list entry: mode=%d pending=%v", m.mode, m.colmanPendingAdd)
	}
	m = update(t, m, listsMsg{picker: true, lists: []api.ListInfo{
		{ID: "42", Name: "cats"},
	}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != modeColumns || len(m.columns) != 2 {
		t.Fatalf("after list add: mode=%d columns=%d", m.mode, len(m.columns))
	}
	c := m.columns[1]
	if c.feed != FeedList || c.listID != "42" || c.listName != "cats" {
		t.Fatalf("added column %+v", c)
	}
}

func TestColumnManagerSavesCanonicalSpecs(t *testing.T) {
	var saved [][]string
	original := saveColumnsLayout
	saveColumnsLayout = func(specs []string) error {
		saved = append(saved, specs)
		return nil
	}
	t.Cleanup(func() { saveColumnsLayout = original })

	m := columnManager(t,
		ColumnSpec{Kind: FeedForYou},
		ColumnSpec{Kind: FeedSearch, Query: "hello world"},
		ColumnSpec{Kind: FeedList, ListID: "42"})
	m.accounts = []config.AccountInfo{{UserID: "u1", Handle: "alice"}}
	m.columns[2].accountID = "u1"
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	if len(saved) != 1 {
		t.Fatalf("save called %d times", len(saved))
	}
	want := []string{"foryou", "search:hello world", "@alice:list:42"}
	for i, item := range want {
		if saved[0][i] != item {
			t.Fatalf("saved[%d]=%q, want %q", i, saved[0][i], item)
		}
	}
	if m.mode != modeColumns {
		t.Fatal("save should stay in the manager")
	}

	// An unloadable layout refuses to save instead of writing a broken spec.
	m.columns[2].accountID = "u-missing"
	before := len(saved)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	if len(saved) != before || m.toast == "" {
		t.Fatalf("bad layout saved anyway (saves=%d toast=%q)", len(saved), m.toast)
	}
}

func TestColumnManagerIgnoresBackgroundResults(t *testing.T) {
	m := columnManager(t, ColumnSpec{Kind: FeedForYou}, ColumnSpec{Kind: FeedFollowing})
	m.columns[1].loading = true
	m = update(t, m, pageMsg{colID: m.columns[1].id, seq: m.columns[1].feedSeq,
		page: &api.TimelinePage{Posts: posts(3)}})
	if len(m.columns[1].posts) != 3 || m.columns[1].loading {
		t.Fatal("background page did not settle while the manager was open")
	}
}

func TestColumnManagerViewShowsHints(t *testing.T) {
	m := columnManager(t, ColumnSpec{Kind: FeedForYou}, ColumnSpec{Kind: FeedFollowing})
	view := m.View()
	// Single words: the hint line wraps inside the box at narrow widths.
	for _, want := range []string{"columns", "for you", "following", "select", "delete", "save"} {
		if !strings.Contains(view, want) {
			t.Fatalf("manager view missing %q:\n%s", want, view)
		}
	}
}
