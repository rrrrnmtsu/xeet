package timeline

import (
	tea "github.com/charmbracelet/bubbletea"
)

// handleMouse turns mouse input into the same state changes the keyboard
// bindings produce, so the two input modes stay one code path. Mouse support
// is opt-out with M because cell-motion tracking swallows terminal text
// selection.
func (m *Model) handleMouse(event tea.MouseEvent) (tea.Model, tea.Cmd) {
	if !m.mouseOn {
		return *m, nil
	}
	switch {
	case m.help:
		return *m, nil
	case m.altText:
		if event.Action == tea.MouseActionPress && event.IsWheel() {
			m.moveAltText(wheelDelta(event.Button))
			return *m, m.imageRepaint()
		}
		return *m, nil
	case m.zoom:
		// Any left click closes the zoom view, matching i/esc.
		if event.Action == tea.MouseActionPress && event.Button == tea.MouseButtonLeft {
			m.zoom = false
			return *m, m.imageRepaint()
		}
		return *m, nil
	}
	switch m.mode {
	case modeFeed, modeThread:
		if event.Action == tea.MouseActionPress && event.IsWheel() {
			return *m, m.wheelMouse(event)
		}
		if event.Action == tea.MouseActionPress && event.Button == tea.MouseButtonLeft {
			return *m, m.clickMouse(event)
		}
	}
	return *m, nil
}

func wheelDelta(button tea.MouseButton) int {
	if button == tea.MouseButtonWheelUp {
		return -1
	}
	return 1
}

// wheelMouse scrolls the column under the pointer, borrowing the focused
// column when the pointer is outside every pane.
func (m *Model) wheelMouse(event tea.MouseEvent) tea.Cmd {
	delta := wheelDelta(event.Button)
	if m.mode == modeFeed {
		if index := m.layout().columnAt(event.X); index >= 0 {
			m.setFocus(index)
		}
	}
	m.moveSelection(m.cur().selected + delta)
	return m.imageRepaint(m.requestPreviews(), m.maybeLoadMore())
}

// clickMouse selects what the pointer is on: clicking a header focuses that
// column, clicking a post selects it, and clicking the post that is already
// selected opens its replies like enter.
func (m *Model) clickMouse(event tea.MouseEvent) tea.Cmd {
	layout := m.layout()
	if m.mode == modeFeed {
		index := layout.columnAt(event.X)
		if index < 0 {
			// Clicks between panes or on the margins focus nothing.
			return nil
		}
		m.setFocus(index)
		if event.Y == layout.top-1 {
			// The column header row: focusing is all it asks for.
			return m.imageRepaint()
		}
	}
	if event.Y < layout.top || event.Y >= layout.top+layout.height {
		return nil
	}
	c := m.cur()
	line := c.viewport.YOffset + (event.Y - layout.top)
	target := postAtLine(c.starts, c.ends, line)
	if target < 0 {
		return nil
	}
	if target == c.selected {
		if m.mode == modeFeed {
			return m.openSelectedThread()
		}
		return nil
	}
	m.moveSelection(target)
	return m.imageRepaint(m.requestPreviews())
}

// setFocus moves the highlighted column and lays out the equal-width panes
// again, mirroring what tab handling does.
func (m *Model) setFocus(index int) {
	if index < 0 || index >= len(m.columns) || index == m.focus {
		return
	}
	m.focus = index
	m.resize()
}
