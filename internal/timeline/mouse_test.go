package timeline

import (
	"strings"
	"testing"

	"github.com/melqtx/xeet/pkg/api"

	tea "github.com/charmbracelet/bubbletea"
)

// layoutLines renders the current frame and splits it into rows, the surface
// mouse coordinates land on.
func layoutLines(t *testing.T, m Model) []string {
	t.Helper()
	return strings.Split(m.View(), "\n")
}

func loadFeed(t *testing.T, m Model, count int) Model {
	t.Helper()
	return update(t, m, pageMsg{page: &api.TimelinePage{Posts: posts(count)}})
}

func mouseClick(x, y int) tea.MouseMsg {
	return tea.MouseMsg(tea.MouseEvent{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
}

func mouseWheel(x, y int, button tea.MouseButton) tea.MouseMsg {
	return tea.MouseMsg(tea.MouseEvent{X: x, Y: y, Action: tea.MouseActionPress, Button: button})
}

func indexInLines(lines []string, needle string) int {
	for i, line := range lines {
		if strings.Contains(line, needle) {
			return i
		}
	}
	return -1
}

func TestLayoutMatchesRenderedSingleColumn(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 10)

	layout := m.layout()
	lines := layoutLines(t, m)
	if layout.top >= len(lines) {
		t.Fatalf("layout top %d past %d rendered lines", layout.top, len(lines))
	}
	want := layout.top + m.cur().viewport.YOffset + m.cur().starts[0]
	if got := indexInLines(lines, "@cat"); got != want {
		t.Fatalf("first post handle at line %d, layout says %d", got, want)
	}
	if layout.left < 0 || strings.Index(lines[0], "xeet") < layout.left {
		t.Fatalf("header margin %d not honored in frame", layout.left)
	}
}

func TestLayoutMatchesRenderedColumns(t *testing.T) {
	m := New()
	m.width, m.height = 140, 30
	m.configureColumns([]ColumnSpec{{Kind: FeedForYou}, {Kind: FeedFollowing}, {Kind: FeedBookmarks}})
	m.resize()
	for i := range m.columns {
		m.columns[i].loading = false
		m.columns[i].posts = posts(3)
		m.syncFeedColumn(&m.columns[i], m.layout().width, i == m.focus)
	}

	layout := m.layout()
	lines := layoutLines(t, m)
	if layout.count != 3 {
		t.Fatalf("visible columns = %d, want 3", layout.count)
	}
	// Each column's header label sits on the row above the viewport and
	// inside that column's x-range.
	for i, label := range []string{"for you", "following", "bookmarks"} {
		row := lines[layout.top-1]
		at := strings.Index(row, label)
		if at < 0 {
			t.Fatalf("column %d label %q missing from header row", i, label)
		}
		start := layout.left + i*(layout.width+layout.gutter)
		if at < start || at >= start+layout.width {
			t.Fatalf("column %d label at %d, x-range is [%d,%d)", i, at, start, start+layout.width)
		}
	}
	want := layout.top + m.columns[0].viewport.YOffset + m.columns[0].starts[0]
	if got := indexInLines(lines, "@cat"); got != want {
		t.Fatalf("first post handle at line %d, layout says %d", got, want)
	}
}

func TestClickSelectsPostAndClickAgainOpensThread(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 10)
	layout := m.layout()

	y := layout.top + m.cur().starts[2]
	m = update(t, m, mouseClick(layout.left+5, y))
	if m.cur().selected != 2 {
		t.Fatalf("click selected %d, want 2", m.cur().selected)
	}
	// A second click on the already-selected post is enter.
	m = update(t, m, mouseClick(layout.left+5, y))
	if m.mode != modeThread || !m.cur().threadLoading {
		t.Fatalf("second click did not open the thread (mode=%d)", m.mode)
	}
}

func TestClickColumnHeaderMovesFocus(t *testing.T) {
	m := New()
	m.width, m.height = 140, 30
	m.configureColumns([]ColumnSpec{{Kind: FeedForYou}, {Kind: FeedFollowing}})
	m.resize()
	layout := m.layout()
	if layout.count != 2 {
		t.Fatalf("visible columns = %d", layout.count)
	}
	x := layout.left + (layout.width + layout.gutter) + 2
	m = update(t, m, mouseClick(x, layout.top-1))
	if m.focus != 1 {
		t.Fatalf("header click left focus on %d", m.focus)
	}
}

func TestWheelScrollsHoveredColumn(t *testing.T) {
	m := New()
	m.width, m.height = 140, 30
	m.configureColumns([]ColumnSpec{{Kind: FeedForYou}, {Kind: FeedFollowing}})
	m.resize()
	for i := range m.columns {
		m.columns[i].loading = false
		m.columns[i].posts = posts(10)
		m.syncFeedColumn(&m.columns[i], m.layout().width, i == m.focus)
	}
	layout := m.layout()
	x := layout.left + (layout.width + layout.gutter) + 2 // over the second pane
	// One event scrolls one line: the selection re-anchors to the post now
	// at the top only once the offset crosses into the next post.
	for i := 0; i < 5; i++ {
		m = update(t, m, mouseWheel(x, layout.top, tea.MouseButtonWheelDown))
		m = update(t, m, wheelFlushMsg{seq: m.wheelFlushSeq})
	}
	if m.focus != 1 || m.cur().viewport.YOffset != 5 {
		t.Fatalf("after 5 events: focus=%d offset=%d", m.focus, m.cur().viewport.YOffset)
	}
	// posts(10) blocks are 3 lines plus a gap, so post 1 starts at line 4.
	if m.cur().selected != 1 {
		t.Fatalf("selection did not follow the view: %d", m.cur().selected)
	}
	for i := 0; i < 5; i++ {
		m = update(t, m, mouseWheel(x, layout.top, tea.MouseButtonWheelUp))
	}
	m = update(t, m, wheelFlushMsg{seq: m.wheelFlushSeq})
	if m.cur().viewport.YOffset != 0 || m.cur().selected != 0 {
		t.Fatalf("wheel up did not return: offset=%d selected=%d", m.cur().viewport.YOffset, m.cur().selected)
	}
}

func TestWheelBurstCoalescesIntoOneFlush(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 10)
	// Five down events within one burst window: the accumulated delta
	// applies once, so the view lands five lines down without five
	// relayouts in between.
	for i := 0; i < 5; i++ {
		m = update(t, m, mouseWheel(20, 10, tea.MouseButtonWheelDown))
	}
	if !m.wheelFlushQueued || m.wheelPending[m.cur().id] != 5 {
		t.Fatalf("pending=%v queued=%v", m.wheelPending, m.wheelFlushQueued)
	}
	m = update(t, m, wheelFlushMsg{seq: m.wheelFlushSeq})
	if m.cur().viewport.YOffset != 5 || m.cur().selected != 1 {
		t.Fatalf("offset=%d selected=%d, want 5 lines and the post now at the top", m.cur().viewport.YOffset, m.cur().selected)
	}
	// A stale flush (already consumed) must not move anything again.
	m = update(t, m, wheelFlushMsg{seq: m.wheelFlushSeq})
	if m.cur().viewport.YOffset != 5 {
		t.Fatalf("stale flush moved the view: offset=%d", m.cur().viewport.YOffset)
	}
}

func TestBackgroundResultsDoNotTugTheScrolledView(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 10)
	for i := 0; i < 5; i++ {
		m = update(t, m, mouseWheel(20, 10, tea.MouseButtonWheelDown))
	}
	m = update(t, m, wheelFlushMsg{seq: m.wheelFlushSeq})
	if m.cur().viewport.YOffset != 5 || m.cur().selected != 1 {
		t.Fatalf("setup: offset=%d selected=%d", m.cur().viewport.YOffset, m.cur().selected)
	}
	// A like landing on the anchored post keeps the view where the user put
	// it: the selection is fully visible, so nothing may re-snap.
	m = update(t, m, likeMsg{id: string(rune('a' + 1)), liked: true})
	if m.cur().viewport.YOffset != 5 {
		t.Fatalf("background like tugged the view: offset=%d", m.cur().viewport.YOffset)
	}
}

func TestClickOnGapLineStillSelects(t *testing.T) {
	// The blank separator row between two posts belongs to the post above:
	// clicks and wheel events landing there must not be swallowed.
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 6)
	layout := m.layout()
	gap := layout.top + m.cur().ends[0] + 1 // the blank row under post 0
	m = update(t, m, mouseClick(layout.left+5, gap))
	if m.cur().selected != 0 {
		t.Fatalf("gap click selected %d, want post 0", m.cur().selected)
	}
	m = update(t, m, mouseRight(layout.left+5, gap))
	if !m.menu {
		t.Fatal("right click on the gap did not open the menu")
	}
}

func TestMouseToggleKey(t *testing.T) {
	m := New()
	if !m.mouseOn {
		t.Fatal("mouse should start on")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'M'}})
	if m.mouseOn {
		t.Fatal("M did not turn the mouse off")
	}
	// With the mouse off, clicks must be inert.
	m = loadFeed(t, m, 5)
	layout := m.layout()
	m = update(t, m, mouseClick(layout.left+5, layout.top+m.cur().starts[2]))
	if m.cur().selected != 0 {
		t.Fatalf("click moved the selection while mouse was off: %d", m.cur().selected)
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'M'}})
	m = next.(Model)
	if !m.mouseOn || cmd == nil {
		t.Fatal("second M did not re-enable the mouse")
	}
	if msg := cmd(); msg == nil {
		t.Fatal("second M produced no command")
	}
}

func TestMouseEventsIgnoredWhileTyping(t *testing.T) {
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 5)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = update(t, m, mouseClick(10, 10))
	if m.mode != modeSearch {
		t.Fatalf("click disturbed the search input (mode=%d)", m.mode)
	}
}
