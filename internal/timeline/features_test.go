package timeline

import (
	"strings"
	"testing"

	"github.com/melqtx/xeet/pkg/api"
	"github.com/melqtx/xeet/pkg/config"

	tea "github.com/charmbracelet/bubbletea"
)

func TestThreadViewShowsAncestorContext(t *testing.T) {
	m := NewWithImageMode("off")
	m.width, m.height = 100, 30
	m.cur().loading = false
	m.cur().posts = []api.TimelinePost{
		{ID: "root", Handle: "carol", Text: "the root"},
		{ID: "parent", Handle: "dave", Text: "the parent"},
		{ID: "focal", Handle: "alice", Text: "my reply"},
	}
	m.cur().selected = 2
	m.syncViewport()
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	// The thread page carries the parent chain X returned.
	m = update(t, m, threadMsg{rootID: "focal", seq: m.cur().threadSeq, colID: m.cur().id,
		page: &api.ConversationPage{
			Posts: []api.ConversationPost{
				{TimelinePost: api.TimelinePost{ID: "focal", Handle: "alice", Text: "my reply"}, Depth: 0},
				{TimelinePost: api.TimelinePost{ID: "reply", Handle: "bob", Text: "a reply", InReplyToID: "focal"}, Depth: 1},
			},
			Ancestors: []api.ConversationPost{
				{TimelinePost: api.TimelinePost{ID: "root", Handle: "carol", Text: "the root"}, Depth: -2},
				{TimelinePost: api.TimelinePost{ID: "parent", Handle: "dave", Text: "the parent"}, Depth: -1},
			},
		}})
	view := m.View()
	for _, want := range []string{"↰ @carol: the root", "↰ @dave: the parent", "my reply"} {
		if !strings.Contains(view, want) {
			t.Fatalf("thread view missing %q:\n%s", want, view)
		}
	}
	// Ancestor lines sit above the focal post and are not selectable posts.
	if m.cur().selected != 0 || m.cur().threadPosts[0].ID != "focal" {
		t.Fatalf("selection moved by ancestor context: selected=%d", m.cur().selected)
	}
	// Leaving the thread clears the ancestor context.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if len(m.cur().threadAncestors) != 0 {
		t.Fatalf("ancestors survived esc: %+v", m.cur().threadAncestors)
	}
}

func TestColumnManagerCyclesAccountForNewColumns(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m.configureColumns([]ColumnSpec{{Kind: FeedForYou}})
	m.accounts = []config.AccountInfo{{UserID: "u1", Handle: "alice"}, {UserID: "u2", Handle: "bob"}}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'@'}})
	if m.colmanAccount != "u1" {
		t.Fatalf("after one @: account=%q", m.colmanAccount)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'@'}})
	if m.colmanAccount != "u2" {
		t.Fatalf("after two @: account=%q", m.colmanAccount)
	}
	if !strings.Contains(m.View(), "for @bob") {
		t.Fatalf("picker does not name the target account:\n%s", m.View())
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	if len(m.columns) != 2 || m.columns[1].feed != FeedFollowing || m.columns[1].accountID != "u2" {
		t.Fatalf("added column = %+v", m.columns[len(m.columns)-1])
	}
	// Cycling past the end returns to the default (active) account.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'@'}})
	if m.colmanAccount != "" {
		t.Fatalf("cycle did not wrap to the default: %q", m.colmanAccount)
	}
}

func TestColumnManagerEditsSearchQuery(t *testing.T) {
	m := columnManager(t, ColumnSpec{Kind: FeedForYou}, ColumnSpec{Kind: FeedSearch, Query: "old"})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	if m.mode != modeSearch || !m.colmanEditingSearch || m.searchInput.Value() != "old" {
		t.Fatalf("edit entry: mode=%d editing=%v value=%q", m.mode, m.colmanEditingSearch, m.searchInput.Value())
	}
	m.searchInput.SetValue("new query")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != modeColumns || m.columns[1].searchQuery != "new query" || m.colmanEditingSearch {
		t.Fatalf("after edit: mode=%d query=%q", m.mode, m.columns[1].searchQuery)
	}
	// Escaping the input leaves the query untouched.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m.searchInput.SetValue("abandoned")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != modeColumns || m.columns[1].searchQuery != "new query" {
		t.Fatalf("cancel changed query: %q", m.columns[1].searchQuery)
	}
	// A non-search column reports that it has nothing to edit.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	if m.mode != modeColumns || m.searchInput.Value() == "" {
		t.Fatalf("edit should have been refused on a plain feed: mode=%d", m.mode)
	}
}

func TestColumnManagerDragReorders(t *testing.T) {
	m := columnManager(t,
		ColumnSpec{Kind: FeedForYou}, ColumnSpec{Kind: FeedFollowing}, ColumnSpec{Kind: FeedBookmarks})
	// Row 0 of the list sits at the box top + 4 (border, padding, title, blank).
	box, left, top := m.colmanBox()
	_ = box
	row := func(i int) int { return top + 4 + i }
	x := left + 3
	m = update(t, m, mouseClick(x, row(0)))
	if !m.colmanDragging || m.colSel != 0 {
		t.Fatalf("press did not grab row 0: dragging=%v colSel=%d", m.colmanDragging, m.colSel)
	}
	m = update(t, m, tea.MouseMsg(tea.MouseEvent{X: x, Y: row(2), Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft}))
	if m.columns[2].feed != FeedForYou || m.colSel != 2 {
		t.Fatalf("drag did not move column to row 2: %+v colSel=%d", m.columns, m.colSel)
	}
	m = update(t, m, tea.MouseMsg(tea.MouseEvent{X: x, Y: row(2), Action: tea.MouseActionRelease}))
	if m.colmanDragging {
		t.Fatal("release did not end the drag")
	}
}

func TestThreadWatchNotifiesOnceOnNewReplies(t *testing.T) {
	m := NewWithImageMode("off")
	m.width, m.height = 100, 30
	m.cur().loading = false
	m.cur().posts = posts(1)
	m.syncViewport()
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = update(t, m, threadMsg{rootID: string(rune('a')), seq: m.cur().threadSeq, colID: m.cur().id,
		page: &api.ConversationPage{Posts: []api.ConversationPost{
			{TimelinePost: api.TimelinePost{ID: "a", Text: "root"}, Depth: 0},
		}}})
	tick := threadWatchTickMsg{colID: m.cur().id, rootID: m.cur().threadRootID}
	if _, cmd := m.Update(tick); cmd == nil {
		t.Fatal("watch tick did not reschedule or probe")
	}
	probe := threadProbeMsg{colID: m.cur().id, rootID: m.cur().threadRootID,
		ids: map[string]bool{"a": true, "new1": true}}
	next, cmd := m.Update(probe)
	m = next.(Model)
	if cmd == nil || !strings.Contains(m.toast, "1 new replies") {
		t.Fatalf("probe did not notify: toast=%q", m.toast)
	}
	// The same pending set must not re-toast on the next tick.
	m.toast = ""
	m = update(t, m, probe)
	if strings.Contains(m.toast, "new replies") {
		t.Fatalf("same probe re-toasted: %q", m.toast)
	}
	// Off the thread, the tick dies quietly.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if _, cmd := m.Update(tick); cmd != nil {
		t.Fatal("tick outside the thread should not reschedule")
	}
}

func TestContextMenuHidesImageItemsWithoutMedia(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 4)
	layout := m.layout()
	m = update(t, m, mouseRight(layout.left+5, layout.top+m.cur().starts[1]))
	if !m.menu {
		t.Fatal("menu did not open")
	}
	labels := map[string]bool{}
	for _, item := range m.menuItems {
		labels[item.label] = true
	}
	if labels["zoom image"] || labels["image alt text"] {
		t.Fatalf("text-only post offered image actions: %v", labels)
	}
	if !labels["copy post text"] {
		t.Fatalf("copy post text missing: %v", labels)
	}
	// A post with media gets them back.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m.cur().posts[1].Media = []api.TimelineMedia{{URL: "https://pbs.twimg.com/x.jpg", Type: "photo"}}
	m.cur().posts[1].MediaCount = 1
	m.syncViewport()
	layout = m.layout()
	m = update(t, m, mouseRight(layout.left+5, layout.top+m.cur().starts[1]))
	labels = map[string]bool{}
	for _, item := range m.menuItems {
		labels[item.label] = true
	}
	if !labels["zoom image"] || !labels["image alt text"] {
		t.Fatalf("media post lost image actions: %v", labels)
	}
}

func TestClickActionLineTogglesLike(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 5)
	layout := m.layout()
	// The action row is the last line of the block.
	y := layout.top + m.cur().ends[2] - m.cur().viewport.YOffset
	m = update(t, m, mouseClick(layout.left+5, y))
	if !m.cur().posts[2].Liked || m.cur().selected != 2 {
		t.Fatalf("action-line click did not like post 2: liked=%v selected=%d", m.cur().posts[2].Liked, m.cur().selected)
	}
	// Clicking again unlikes once the optimistic like has settled.
	m = update(t, m, likeMsg{id: m.cur().posts[2].ID, accountID: m.columnAccountID(m.cur()), liked: true})
	m = update(t, m, mouseClick(layout.left+5, y))
	if m.cur().posts[2].Liked {
		t.Fatal("second action-line click did not unlike")
	}
}

func TestToastKindsColorTheFooter(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 3)
	m.showSuccess("saved")
	if m.toastKind != toastSuccess {
		t.Fatalf("toastKind = %v", m.toastKind)
	}
	m.showError("broken")
	if m.toastKind != toastError {
		t.Fatalf("toastKind = %v", m.toastKind)
	}
	if !strings.Contains(m.View(), "broken") {
		t.Fatal("error toast not rendered")
	}
}

func TestSelectedPreviewUpgradesToLarge(t *testing.T) {
	// A cached medium preview for the selected post must trigger a large
	// fetch the next time previews are requested.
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
	m.previews[m.cur().posts[0].ID] = previewState{variant: "medium", columns: 40, rows: 10}
	cmd := m.requestPreviews()
	if cmd == nil {
		t.Fatal("no upgrade command scheduled for the selected post")
	}
	if state, ok := m.previews[m.cur().posts[0].ID]; !ok || !state.upgrading {
		t.Fatalf("upgrade not marked in flight: %+v", state)
	}
	// While in flight, nothing is scheduled again.
	if again := m.maybeUpgradeSelectedPreview(); again != nil {
		t.Fatal("upgrade was scheduled twice")
	}
	// A failed upgrade keeps the medium preview on display.
	failed := previewMsg{postID: m.cur().posts[0].ID, colID: m.cur().id, variant: "large", err: errTest}
	m.storePreview(failed)
	if state := m.previews[m.cur().posts[0].ID]; state.variant != "medium" || state.err != nil {
		t.Fatalf("failed upgrade clobbered the preview: %+v", state)
	}
}

var errTest = &testError{}

type testError struct{}

func (*testError) Error() string { return "boom" }
