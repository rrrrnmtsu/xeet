package timeline

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// menuItem is one row of the right-click menu. run mirrors what the matching
// keyboard binding does, so the menu never grows a second implementation of
// an action that could drift from the keys.
type menuItem struct {
	label string
	hint  string
	run   func(m *Model) tea.Cmd
}

// contextMenuItems builds the action list for the post the pointer is on.
// The feed and the thread expose different enter semantics, so the menu does
// too, and items a post cannot use (image actions on a text-only post) are
// left out instead of sitting there doing nothing.
func (m Model) contextMenuItems() []menuItem {
	post, hasPost := m.currentPost()
	hasMedia := hasPost && len(post.Media) > 0
	media := func() []menuItem {
		if !hasMedia {
			return nil
		}
		return []menuItem{
			{label: "zoom image", hint: "i", run: func(m *Model) tea.Cmd { return m.zoomSelected() }},
			{label: "image alt text", hint: "A", run: func(m *Model) tea.Cmd { return m.showAltText() }},
		}
	}
	copyText := menuItem{label: "copy post text", hint: "C", run: func(m *Model) tea.Cmd { return m.copySelectedText() }}
	if m.mode == modeThread {
		var items []menuItem
		if len(m.cur().threadAncestors) > 0 {
			items = append(items, menuItem{label: "open parent thread", hint: "p",
				run: func(m *Model) tea.Cmd { return m.openParentThread() }})
		}
		items = append(items,
			menuItem{label: m.expandLabel(), hint: "enter", run: func(m *Model) tea.Cmd {
				return m.toggleExpanded()
			}},
			menuItem{label: "reply to selected", hint: "r", run: func(m *Model) tea.Cmd {
				if post, ok := m.currentPost(); ok {
					model, cmd := m.beginReply(post)
					*m = model.(Model)
					return cmd
				}
				return nil
			}},
			menuItem{label: m.likeLabel(), hint: "l", run: func(m *Model) tea.Cmd { return m.toggleSelectedLike() }},
			copyText,
			menuItem{label: "open in browser", hint: "o", run: func(m *Model) tea.Cmd { return m.openSelected() }},
		)
		items = append(items, media()...)
		items = append(items, menuItem{label: "copy link", hint: "y", run: func(m *Model) tea.Cmd { return m.copySelectedLink() }})
		return items
	}
	items := []menuItem{
		{label: "open replies", hint: "enter", run: func(m *Model) tea.Cmd {
			return m.openSelectedThread()
		}},
		{label: m.expandLabel(), hint: "e", run: func(m *Model) tea.Cmd {
			return m.toggleExpanded()
		}},
		{label: "reply", hint: "r", run: func(m *Model) tea.Cmd {
			if post, ok := m.currentPost(); ok {
				model, cmd := m.beginReply(post)
				*m = model.(Model)
				return cmd
			}
			return nil
		}},
		{label: m.likeLabel(), hint: "l", run: func(m *Model) tea.Cmd { return m.toggleSelectedLike() }},
		copyText,
		{label: "open in browser", hint: "o", run: func(m *Model) tea.Cmd { return m.openSelected() }},
	}
	items = append(items, media()...)
	items = append(items, menuItem{label: "copy link", hint: "y", run: func(m *Model) tea.Cmd { return m.copySelectedLink() }})
	return items
}

func (m Model) expandLabel() string {
	if m.cur().expanded {
		return "collapse"
	}
	return "read full post"
}

func (m Model) likeLabel() string {
	if post, ok := m.currentPost(); ok && post.Liked {
		return "unlike"
	}
	return "like"
}

// toggleExpanded is the enter/space/e action shared by the feed and the
// thread, extracted so the menu hands out the same behavior.
func (m *Model) toggleExpanded() tea.Cmd {
	if len(m.cur().posts) == 0 && m.mode != modeThread {
		return nil
	}
	m.cur().expanded = !m.cur().expanded
	m.syncViewport()
	m.ensureSelectedVisible()
	return m.imageRepaint()
}

// openContextMenu selects the post under the pointer the way a left click
// would, then drops the menu at the cursor. Right-clicking is select-first:
// every menu action runs against the post it was opened on.
func (m *Model) openContextMenu(event tea.MouseEvent) tea.Cmd {
	layout := m.layout()
	if m.mode == modeFeed {
		index := layout.columnAt(event.X)
		if index < 0 {
			return nil
		}
		m.setFocus(index)
		if event.Y == layout.top-1 {
			return m.imageRepaint()
		}
	}
	if event.Y < layout.top || event.Y >= layout.top+layout.height {
		return nil
	}
	c := m.cur()
	line := c.viewport.YOffset + (event.Y - layout.top)
	target := postAtLine(c.starts, line)
	if target < 0 {
		return nil
	}
	m.moveSelection(target)

	m.menuItems = m.contextMenuItems()
	m.menuSel = 0
	m.menuW, m.menuH = m.menuSize()
	m.menuX = max(0, min(event.X, m.width-m.menuW))
	// One row below the cursor, clamped so the box stays on screen.
	m.menuY = max(0, min(event.Y+1, m.height-m.menuH))
	m.menu = true
	return m.imageRepaint(m.requestPreviews())
}

func (m Model) menuSize() (int, int) {
	labelWidth, hintWidth := 0, 0
	for _, item := range m.menuItems {
		labelWidth = max(labelWidth, lipgloss.Width(item.label))
		hintWidth = max(hintWidth, lipgloss.Width(item.hint))
	}
	width := labelWidth + 2 + hintWidth
	// Border rows top and bottom, one title row, vertical padding none.
	return width + 4, len(m.menuItems) + 3
}

// handleMenuMouse routes pointer input while the menu is open: an item click
// runs the action, anything else closes.
func (m *Model) handleMenuMouse(event tea.MouseEvent) (tea.Model, tea.Cmd) {
	if event.Action != tea.MouseActionPress {
		return *m, nil
	}
	close := func() (tea.Model, tea.Cmd) {
		m.menu = false
		return *m, m.imageRepaint()
	}
	if event.Button == tea.MouseButtonRight {
		// A second right click closes, like toggling the menu off.
		return close()
	}
	if event.Button != tea.MouseButtonLeft {
		return *m, nil
	}
	if event.X < m.menuX || event.X >= m.menuX+m.menuW ||
		event.Y < m.menuY || event.Y >= m.menuY+m.menuH {
		return close()
	}
	index := event.Y - m.menuY - 2 // border + title rows sit above item 0
	if index < 0 || index >= len(m.menuItems) {
		return close()
	}
	m.menu = false
	item := m.menuItems[index]
	return *m, item.run(m)
}

// updateContextMenuKey navigates the open menu. Any other key closes the
// menu and is swallowed, so the next press reaches the feed underneath.
func (m Model) updateContextMenuKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.menu = false
		return m, m.imageRepaint()
	case "j", "down":
		m.menuSel = min(len(m.menuItems)-1, m.menuSel+1)
	case "k", "up":
		m.menuSel = max(0, m.menuSel-1)
	case "enter":
		if m.menuSel < 0 || m.menuSel >= len(m.menuItems) {
			m.menu = false
			return m, m.imageRepaint()
		}
		m.menu = false
		item := m.menuItems[m.menuSel]
		cmd := item.run(&m)
		return m, cmd
	default:
		m.menu = false
		return m, m.imageRepaint()
	}
	return m, m.imageRepaint()
}

// renderMenuBox draws the bordered menu; item rows highlight the selection.
func (m Model) renderMenuBox() string {
	labelWidth, hintWidth := 0, 0
	for _, item := range m.menuItems {
		labelWidth = max(labelWidth, lipgloss.Width(item.label))
		hintWidth = max(hintWidth, lipgloss.Width(item.hint))
	}
	inner := labelWidth + 2 + hintWidth
	rows := make([]string, 0, len(m.menuItems)+1)
	rows = append(rows, lipgloss.NewStyle().Foreground(pink).Bold(true).Width(inner).Render("post"))
	for i, item := range m.menuItems {
		text := fmt.Sprintf("%-*s  %*s", labelWidth, item.label, hintWidth, item.hint)
		if i == m.menuSel {
			rows = append(rows, lipgloss.NewStyle().
				Foreground(bright).Background(blue).Width(inner).Render(text))
			continue
		}
		rows = append(rows, lipgloss.NewStyle().Foreground(muted).Width(inner).Render(text))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lavender).
		Padding(0, 1).Render(strings.Join(rows, "\n"))
}

// overlayMenu splices the menu box into the rendered frame at its stored
// position. Each spliced row is padded to the row it covers, so the feed
// text under the menu never bleeds through the sides.
func (m Model) overlayMenu(base string) string {
	box := m.renderMenuBox()
	lines := strings.Split(base, "\n")
	boxLines := strings.Split(box, "\n")
	for i, boxLine := range boxLines {
		row := m.menuY + i
		if row >= len(lines) {
			break
		}
		baseWidth := lipgloss.Width(lines[row])
		right := baseWidth - m.menuX - lipgloss.Width(boxLine)
		if right < 0 {
			right = 0
		}
		lines[row] = strings.Repeat(" ", m.menuX) + boxLine + strings.Repeat(" ", right)
	}
	return strings.Join(lines, "\n")
}
