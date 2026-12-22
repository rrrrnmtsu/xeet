package timeline

import (
	"time"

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
		if event.Action == tea.MouseActionPress && event.Button == tea.MouseButtonRight {
			return *m, m.openContextMenu(event)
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

// wheelFlushMsg applies the wheel deltas accumulated since the last flush.
// Trackpads report wheel events at high frequency, and moving the selection
// relayouts the frame on each one, so bursts arrive faster than xeet can
// repaint and scrolling feels erratic: too far one moment, unresponsive the
// next. Batching the deltas onto a short tick gives one relayout per burst.
type wheelFlushMsg struct{ seq int }

const wheelFlushInterval = 50 * time.Millisecond

// wheelMouse accumulates the event onto the column under the pointer and
// schedules the flush tick. Deltas are keyed by column id, so a burst that
// drifts across panes still lands where each event was aimed.
func (m *Model) wheelMouse(event tea.MouseEvent) tea.Cmd {
	if m.mode != modeFeed && m.mode != modeThread {
		return nil
	}
	var colID int
	if m.mode == modeFeed {
		index := m.layout().columnAt(event.X)
		if index < 0 {
			colID = m.cur().id
		} else {
			colID = m.columns[index].id
		}
	} else {
		colID = m.cur().id
	}
	if m.wheelPending == nil {
		m.wheelPending = map[int]int{}
	}
	m.wheelPending[colID] += wheelDelta(event.Button)
	if m.wheelFlushQueued {
		return nil
	}
	m.wheelFlushQueued = true
	m.wheelFlushSeq++
	seq := m.wheelFlushSeq
	return tea.Tick(wheelFlushInterval, func(time.Time) tea.Msg { return wheelFlushMsg{seq: seq} })
}

// applyWheelFlush scrolls each accumulated column once and repaints a single
// frame for the whole burst. Only the columns whose selection actually moved
// get their content re-rendered, so a burst costs at most a few pane repaints
// and the motion stays continuous.
func (m *Model) applyWheelFlush(msg wheelFlushMsg) tea.Cmd {
	m.wheelFlushQueued = false
	if msg.seq != m.wheelFlushSeq || len(m.wheelPending) == 0 {
		m.wheelPending = nil
		return nil
	}
	pending := m.wheelPending
	m.wheelPending = nil
	if m.mode != modeFeed && m.mode != modeThread {
		return nil
	}
	changed := false
	for colID, delta := range pending {
		c := m.columnByID(colID)
		if c == nil || delta == 0 {
			continue
		}
		if m.mode == modeFeed {
			// A burst that drifted over another pane moves focus there,
			// matching where the next wheel events will keep landing.
			for index := range m.columns {
				if m.columns[index].id == colID {
					m.setFocus(index)
					break
				}
			}
		}
		changed = m.scrollViewport(c, delta) || changed
	}
	if !changed {
		return nil
	}
	m.toast = ""
	return m.imageRepaint(m.requestPreviews(), m.maybeLoadMore())
}

const (
	// wheelLinesPerEvent is the scroll distance one wheel event buys. One
	// line keeps trackpad momentum continuous instead of lurching; the
	// coalesced burst still applies every event's worth of motion.
	wheelLinesPerEvent = 1
	// wheelAnchorInset is how far below the viewport top the selection
	// anchors, so keyboard navigation after a scroll keeps the scrolloff
	// margin working without a visible jump.
	wheelAnchorInset = 2
)

// scrollViewport moves the pane line-by-line and re-anchors the selection to
// the post now at the top, so wheel scrolling is continuous instead of
// jumping post-by-post. The content is re-rendered only when the selection
// moved: a pure offset change is a cheap line shift for the diff renderer.
func (m *Model) scrollViewport(c *column, delta int) bool {
	if len(c.posts) == 0 || len(c.starts) == 0 {
		return false
	}
	maxTop := max(0, c.ends[len(c.ends)-1]+1-c.viewport.Height)
	offset := max(0, min(maxTop, c.viewport.YOffset+delta*wheelLinesPerEvent))
	if offset == c.viewport.YOffset {
		return false
	}
	c.viewport.YOffset = offset
	target := postAtLine(c.starts, offset+wheelAnchorInset)
	if target < 0 {
		target = len(c.starts) - 1
	}
	if target != c.selected {
		c.selected = target
		c.expanded = false
		if m.mode == modeThread {
			m.syncViewport()
		} else {
			m.syncFeedColumn(c, c.viewport.Width, c == m.cur())
		}
	}
	return true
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
	target := postAtLine(c.starts, line)
	if target < 0 {
		return nil
	}
	// The action row is the last line of a post block: clicking it toggles
	// the like directly, like clicking the heart in the web app.
	if target < len(c.ends) && line == c.ends[target] {
		if target != c.selected {
			m.moveSelection(target)
		}
		return m.toggleSelectedLike()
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
