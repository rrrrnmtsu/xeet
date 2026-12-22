package timeline

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func mouseRight(x, y int) tea.MouseMsg {
	return tea.MouseMsg(tea.MouseEvent{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonRight})
}

func contextMenu(t *testing.T, target int) Model {
	t.Helper()
	m := New()
	m.width, m.height = 100, 30
	m.resize()
	m = loadFeed(t, m, 8)
	layout := m.layout()
	m = update(t, m, mouseRight(layout.left+5, layout.top+m.cur().starts[target]))
	if !m.menu {
		t.Fatal("right click did not open the context menu")
	}
	return m
}

func TestRightClickSelectsPostAndOpensMenu(t *testing.T) {
	m := contextMenu(t, 2)
	if m.cur().selected != 2 {
		t.Fatalf("right click left the selection on %d", m.cur().selected)
	}
	if m.menuItems[0].label != "open replies" {
		t.Fatalf("first feed item = %q", m.menuItems[0].label)
	}
	if m.menuItems[3].label != "like" {
		t.Fatalf("like item = %q", m.menuItems[3].label)
	}
}

func TestMenuRenderShowsAtPosition(t *testing.T) {
	m := contextMenu(t, 1)
	view := m.View()
	lines := strings.Split(view, "\n")
	// The box's title row sits one row inside the border at menuY+1.
	row := m.menuY + 1
	if row >= len(lines) || !strings.Contains(lines[row], "post") {
		t.Fatalf("menu box not rendered at row %d:\n%s", row, view)
	}
	if !strings.Contains(view, "open replies") || !strings.Contains(view, "copy link") {
		t.Fatalf("menu items missing:\n%s", view)
	}
	// Rows above the box still show the feed.
	if !strings.Contains(lines[0], "xeet") {
		t.Fatalf("frame above the menu was destroyed:\n%s", lines[0])
	}
}

func TestMenuEnterRunsTheAction(t *testing.T) {
	m := contextMenu(t, 3)
	// First item is "open replies": enter opens the thread for the post the
	// menu was opened on.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.menu {
		t.Fatal("enter left the menu open")
	}
	if m.mode != modeThread || m.cur().threadRootID != string(rune('a'+3)) {
		t.Fatalf("enter did not open the replies (mode=%d root=%q)", m.mode, m.cur().threadRootID)
	}
}

func TestMenuLikeItemOptimisticallyLikes(t *testing.T) {
	m := contextMenu(t, 1)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if m.menuSel != 3 {
		t.Fatalf("menuSel=%d, want the like row", m.menuSel)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.menu {
		t.Fatal("enter left the menu open")
	}
	if !m.cur().posts[1].Liked || m.cur().posts[1].LikeCount != 1 {
		t.Fatalf("like did not run: %+v", m.cur().posts[1])
	}
}

func TestMenuEscCloses(t *testing.T) {
	m := contextMenu(t, 2)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.menu {
		t.Fatal("esc did not close the menu")
	}
	if !strings.Contains(m.View(), "post") || strings.Contains(m.View(), "copy link") {
		t.Fatal("menu is still drawn after esc")
	}
}

func TestMenuClickRunsItemAndOutsideCloses(t *testing.T) {
	m := contextMenu(t, 1)
	// The like row sits two rows below the box top (border + title).
	m = update(t, m, mouseClick(m.menuX+3, m.menuY+2+3))
	if m.menu {
		t.Fatal("item click left the menu open")
	}
	if !m.cur().posts[1].Liked {
		t.Fatal("clicked item did not run")
	}
	// A click far outside the box closes without acting.
	m = contextMenu(t, 1)
	m = update(t, m, mouseClick(1, 1))
	if m.menu {
		t.Fatal("outside click did not close the menu")
	}
	if m.cur().posts[1].Liked {
		t.Fatal("outside click ran an action")
	}
}

func TestSecondRightClickTogglesMenuOff(t *testing.T) {
	m := contextMenu(t, 2)
	layout := m.layout()
	m = update(t, m, mouseRight(layout.left+5, layout.top+m.cur().starts[2]))
	if m.menu {
		t.Fatal("second right click did not close the menu")
	}
}

func TestMenuClampsToScreen(t *testing.T) {
	m := New()
	m.width, m.height = 60, 12
	m.resize()
	m = loadFeed(t, m, 6)
	// Bottom-right corner click: the box must still fit inside the frame.
	m = update(t, m, mouseRight(55, 10))
	if !m.menu {
		t.Fatal("menu did not open at the corner")
	}
	if m.menuX+m.menuW > m.width || m.menuY+m.menuH > m.height {
		t.Fatalf("box (%d+%d,%d+%d) overflows %dx%d", m.menuX, m.menuW, m.menuY, m.menuH, m.width, m.height)
	}
}

func TestThreadContextMenuIsModeAware(t *testing.T) {
	m := NewWithImageMode("off")
	m.cur().loading = false
	m.cur().posts = posts(2)
	m.cur().selected = 0
	m.syncViewport()
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != modeThread {
		t.Fatal("setup: thread did not open")
	}
	layout := m.layout()
	m = update(t, m, mouseRight(layout.left+5, layout.top+layout.height/2))
	if !m.menu {
		t.Fatal("right click in the thread did not open the menu")
	}
	if m.menuItems[0].label != "read full post" {
		t.Fatalf("thread menu first item = %q", m.menuItems[0].label)
	}
	if m.menuItems[1].label != "reply to selected" {
		t.Fatalf("thread menu second item = %q", m.menuItems[1].label)
	}
}
