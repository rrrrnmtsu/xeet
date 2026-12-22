package timeline

import (
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

func (m *Model) beginSearch() tea.Cmd {
	m.searchReturn = m.mode
	m.searchInput.SetValue(m.cur().searchQuery)
	m.mode = modeSearch
	return m.imageRepaint(m.searchInput.Focus())
}

func (m Model) cancelSearch() (tea.Model, tea.Cmd) {
	m.mode = m.searchReturn
	m.searchInput.Blur()
	m.colmanPendingAdd = false
	m.colmanEditingSearch = false
	m.syncViewport()
	m.keepSelectedVisible()
	return m, m.imageRepaint(m.requestPreviews())
}

// searchTargetColumn is the column a search submit applies to: the focused
// one normally, or the managed column when editing its query from the column
// manager.
func (m *Model) searchTargetColumn() *column {
	if m.colmanEditingSearch && m.colSel >= 0 && m.colSel < len(m.columns) {
		return &m.columns[m.colSel]
	}
	return m.cur()
}

func (m Model) updateSearch(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case threadMsg:
		if m.searchReturn != modeThread {
			return m, nil
		}
		return m.applyThreadPage(msg, false)
	case pageMsg:
		return m.applyFeedPage(msg)
	case likeMsg:
		m.settleLike(msg)
		return m, nil
	case previewMsg:
		m.storePreview(msg)
		return m, nil
	case spinner.TickMsg:
		if m.cur().loading || m.cur().loadingMore || m.cur().refreshing || m.cur().threadLoading || m.cur().threadMore {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
	}

	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "esc":
			return m.cancelSearch()
		case "tab":
			// Toggle between X's Top and Latest rankings for this column.
			target := m.searchTargetColumn()
			target.searchLatest = !target.searchLatest
			return m, m.imageRepaint()
		case "enter":
			query := strings.TrimSpace(m.searchInput.Value())
			if query == "" {
				return m.cancelSearch()
			}
			m.searchInput.Blur()
			if m.colmanEditingSearch {
				m.colmanEditingSearch = false
				m.mode = modeColumns
				c := &m.columns[m.colSel]
				c.searchQuery = query
				cmd := m.resetColumnFeed(c, FeedSearch)
				m.resize()
				return m, m.imageRepaint(tea.Batch(m.spinner.Tick, cmd))
			}
			if m.colmanPendingAdd {
				m.mode = modeColumns
				return m, m.handleColumnManagerAddSearch(query)
			}
			m.cur().searchQuery = query
			m.mode = modeFeed
			return m, m.setFeed(FeedSearch)
		}
	}

	var cmd tea.Cmd
	m.searchInput, cmd = m.searchInput.Update(msg)
	return m, cmd
}
