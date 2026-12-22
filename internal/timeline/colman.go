package timeline

import (
	"fmt"
	"math"
	"strings"

	"github.com/melqtx/xeet/pkg/api"
	"github.com/melqtx/xeet/pkg/config"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// saveColumnsLayout persists the canonical spec list to the saved layout
// setting. A package variable so tests can capture what the TUI would save.
var saveColumnsLayout = func(specs []string) error {
	mgr, err := config.NewConfigManager()
	if err != nil {
		return err
	}
	return mgr.SaveColumns(specs)
}

func (m *Model) beginColumnManager() tea.Cmd {
	m.colSel = min(m.focus, len(m.columns)-1)
	m.colmanAdding = false
	m.colmanEditingSearch = false
	m.colmanDragging = false
	m.colmanAccount = ""
	m.colmanUndo = nil
	m.mode = modeColumns
	return m.imageRepaint()
}

// exitColumnManager returns to the feed with the cursor on the column that was
// being managed, so what the user was editing is what they see.
func (m *Model) exitColumnManager() tea.Cmd {
	m.colmanAdding = false
	m.colmanPendingAdd = false
	m.colmanEditingSearch = false
	m.colmanDragging = false
	m.mode = modeFeed
	m.focus = min(m.colSel, len(m.columns)-1)
	m.syncViewport()
	m.keepSelectedVisible()
	return m.imageRepaint(m.requestPreviews())
}

func (m Model) updateColumnManager(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case pageMsg:
		return m.applyFeedPage(msg)
	case previewMsg:
		return m, m.applyPreview(msg)
	case likeMsg:
		m.settleLike(msg)
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case tea.MouseMsg:
		return m.handleColmanMouse(tea.MouseEvent(msg))
	}

	if key, ok := msg.(tea.KeyMsg); ok {
		if m.colmanAdding {
			return m.updateColumnManagerAdd(key)
		}
		switch key.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "esc", "x", "X":
			return m, m.exitColumnManager()
		case "j", "down":
			m.colSel = min(len(m.columns)-1, m.colSel+1)
		case "k", "up":
			m.colSel = max(0, m.colSel-1)
		case "h", "left":
			m.moveColumn(-1)
		case "l", "right":
			m.moveColumn(1)
		case "a":
			m.colmanAdding = true
			m.colmanKindSel = 0
		case "e":
			return m, m.beginEditSearch()
		case "d":
			return m, m.removeColumnIfAllowed()
		case "u":
			return m, m.undoColumnRemoval()
		case "s":
			return m, m.persistColumns()
		}
	}
	return m, m.imageRepaint()
}

// updateColumnManagerAdd handles the "add a column" kind picker.

func (m Model) updateColumnManagerAdd(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc", "a", "q":
		m.colmanAdding = false
	case "j", "down":
		m.colmanKindSel = min(columnKindCount-1, m.colmanKindSel+1)
	case "k", "up":
		m.colmanKindSel = max(0, m.colmanKindSel-1)
	case "1", "2", "3", "4", "5":
		m.colmanKindSel = int(key.String()[0] - '1')
		return m.addKind()
	case "@":
		m.cycleColmanAccount()
	case "enter":
		return m.addKind()
	}
	return m, m.imageRepaint()
}

// cycleColmanAccount steps the account new columns are added for: the active
// account first, then each saved account. The chosen account is carried into
// the plain feeds, the search flow and the list picker alike.
func (m *Model) cycleColmanAccount() {
	if len(m.accounts) == 0 {
		m.colmanAccount = ""
		return
	}
	if m.colmanAccount == "" {
		m.colmanAccount = m.accounts[0].UserID
		return
	}
	for i, account := range m.accounts {
		if account.UserID == m.colmanAccount {
			if i+1 < len(m.accounts) {
				m.colmanAccount = m.accounts[i+1].UserID
			} else {
				m.colmanAccount = ""
			}
			return
		}
	}
	m.colmanAccount = ""
}

// addKind appends the chosen feed kind. Search and list reuse the existing
// input flows, which come back through colmanPendingAdd instead of swapping
// the focused column's feed.
func (m Model) addKind() (tea.Model, tea.Cmd) {
	m.colmanAdding = false
	switch m.colmanKindSel {
	case columnKindForYou:
		return m, m.appendColumn(ColumnSpec{Kind: FeedForYou, AccountID: m.colmanAccount})
	case columnKindFollowing:
		return m, m.appendColumn(ColumnSpec{Kind: FeedFollowing, AccountID: m.colmanAccount})
	case columnKindBookmarks:
		return m, m.appendColumn(ColumnSpec{Kind: FeedBookmarks, AccountID: m.colmanAccount})
	case columnKindSearch:
		m.colmanPendingAdd = true
		m.searchInput.SetValue("")
		m.searchReturn = modeColumns
		m.mode = modeSearch
		return m, m.imageRepaint(m.searchInput.Focus())
	case columnKindList:
		m.colmanPendingAdd = true
		m.listPickerAccount = m.colmanAccount
		m.listPickerOverride = true
		return m, m.beginListPicker()
	}
	return m, nil
}

const (
	columnKindForYou = iota
	columnKindFollowing
	columnKindBookmarks
	columnKindSearch
	columnKindList
	columnKindCount
)

func (m *Model) appendColumn(spec ColumnSpec) tea.Cmd {
	if len(m.columns) >= 4 {
		return m.showError("up to 4 columns")
	}
	c := newColumn(m.nextColID)
	m.nextColID++
	c.feed = spec.Kind
	c.accountID = spec.AccountID
	c.searchQuery = spec.Query
	c.listID = spec.ListID
	if spec.Kind == FeedList && spec.ListID != "" {
		c.listName = spec.ListID
	}
	m.columns = append(m.columns, c)
	m.colSel = len(m.columns) - 1
	m.enforceMultiColumnImageMode()
	m.resize()
	return m.imageRepaint(tea.Batch(m.spinner.Tick, fetchPageSeq(
		m.requestContext(), c.feed, c.searchQuery, c.listID, c.accountID, "", false, c.feedSeq, c.id, c.searchLatest,
	)))
}

func (m *Model) removeColumn() tea.Cmd {
	if len(m.columns) <= 1 {
		return m.showError("at least one column")
	}
	// Remember the removal so 'u' can put the column back where it was.
	removed := m.columns[m.colSel]
	m.colmanUndo = &colmanUndo{column: removed, index: m.colSel}
	m.columns = append(m.columns[:m.colSel], m.columns[m.colSel+1:]...)
	m.colSel = min(m.colSel, len(m.columns)-1)
	m.enforceMultiColumnImageMode()
	m.resize()
	return m.imageRepaint()
}

// undoColumnRemoval restores the last deleted column at its old position.
func (m *Model) undoColumnRemoval() tea.Cmd {
	if m.colmanUndo == nil {
		return m.showInfo("nothing to undo")
	}
	undo := m.colmanUndo
	m.colmanUndo = nil
	if len(m.columns) >= 4 {
		return m.showError("up to 4 columns")
	}
	index := max(0, min(len(m.columns), undo.index))
	m.columns = append(m.columns[:index], append([]column{undo.column}, m.columns[index:]...)...)
	m.colSel = index
	m.enforceMultiColumnImageMode()
	m.resize()
	return m.showSuccess("column restored")
}

func (m *Model) moveColumn(delta int) {
	target := m.colSel + delta
	if target < 0 || target >= len(m.columns) {
		return
	}
	m.columns[m.colSel], m.columns[target] = m.columns[target], m.columns[m.colSel]
	m.colSel = target
}

// handleColumnManagerAddSearch completes an "add column" search started from
// the manager. The normal search path would have replaced the focused
// column's feed; here the query becomes a new pane.
func (m *Model) handleColumnManagerAddSearch(query string) tea.Cmd {
	m.colmanPendingAdd = false
	return m.appendColumn(ColumnSpec{Kind: FeedSearch, Query: query, AccountID: m.colmanAccount})
}

// handleColumnManagerAddList completes an "add column" list started from the
// manager. The list belongs to the account whose lists were browsed, so the
// new column carries that account.
func (m *Model) handleColumnManagerAddList(list api.ListInfo) tea.Cmd {
	m.colmanPendingAdd = false
	cmd := m.appendColumn(ColumnSpec{Kind: FeedList, ListID: list.ID, AccountID: m.listAccountID})
	if len(m.columns) > 0 {
		m.columns[len(m.columns)-1].listName = list.Name
	}
	return cmd
}

// persistColumns serializes the current panes and writes the saved layout.
func (m *Model) persistColumns() tea.Cmd {
	specs, err := m.canonicalColumnSpecs()
	if err != nil {
		return m.showError(err.Error())
	}
	if err := saveColumnsLayout(specs); err != nil {
		return m.showError("couldn't save layout: " + err.Error())
	}
	return m.showSuccess(fmt.Sprintf("saved %d columns", len(specs)))
}

// canonicalColumnSpecs writes each pane back to the spec language
// 'xeet columns save' accepts, so the saved layout reloads exactly what the
// manager shows.
func (m Model) canonicalColumnSpecs() ([]string, error) {
	specs := make([]string, 0, len(m.columns))
	for i := range m.columns {
		c := &m.columns[i]
		var item string
		switch c.feed {
		case FeedForYou:
			item = "foryou"
		case FeedFollowing:
			item = "following"
		case FeedBookmarks:
			item = "bookmarks"
		case FeedSearch:
			if c.searchQuery == "" {
				return nil, fmt.Errorf("column %d is still waiting for a search", i+1)
			}
			if strings.Contains(c.searchQuery, ",") {
				return nil, fmt.Errorf("search queries can't contain commas")
			}
			item = "search:" + c.searchQuery
			if c.searchLatest {
				item = "search-latest:" + c.searchQuery
			}
		case FeedList:
			if c.listID == "" {
				return nil, fmt.Errorf("column %d is still waiting for a list", i+1)
			}
			item = "list:" + c.listID
		}
		if c.accountID != "" {
			handle := m.handleForAccount(c.accountID)
			if handle == "" {
				return nil, fmt.Errorf("column %d's account has no saved handle", i+1)
			}
			item = "@" + handle + ":" + item
		}
		specs = append(specs, item)
	}
	return specs, nil
}

// handleForAccount resolves a user id to the handle the spec prefix needs.
func (m Model) handleForAccount(accountID string) string {
	for _, account := range m.accounts {
		if account.UserID == accountID {
			return account.Handle
		}
	}
	return ""
}

// moveColumnTo reorders the managed column to target, used by the drag
// gesture in the manager.
func (m *Model) moveColumnTo(target int) {
	if target < 0 || target >= len(m.columns) || target == m.colSel {
		return
	}
	col := m.columns[m.colSel]
	m.columns = append(m.columns[:m.colSel], m.columns[m.colSel+1:]...)
	m.columns = append(m.columns[:target], append([]column{col}, m.columns[target:]...)...)
	m.colSel = target
}

// beginEditSearch opens the search input prefilled with the selected search
// column's query; submitting replaces the query and refetches that column.
func (m *Model) beginEditSearch() tea.Cmd {
	if m.colSel < 0 || m.colSel >= len(m.columns) {
		return m.imageRepaint()
	}
	c := &m.columns[m.colSel]
	if c.feed != FeedSearch {
		return m.showInfo("only search columns have a query to edit")
	}
	m.colmanEditingSearch = true
	m.colmanPendingAdd = false
	m.searchInput.SetValue(c.searchQuery)
	m.searchReturn = modeColumns
	m.mode = modeSearch
	return m.imageRepaint(m.searchInput.Focus())
}

// removeColumnIfAllowed guards delete through one path so the key and any
// future caller give the same feedback on the last column.
func (m *Model) removeColumnIfAllowed() tea.Cmd {
	return m.removeColumn()
}

// colmanBox geometry: the manager box is centered with lipgloss.Place, and
// the mouse hit-testing must land on the same cells, so the offset uses the
// exact rounding Place uses.
func (m Model) colmanBox() (box string, left, top int) {
	box = m.buildColumnManagerBox()
	boxW, boxH := lipgloss.Width(box), lipgloss.Height(box)
	if gap := m.width - boxW; gap > 0 {
		left = int(math.Round(float64(gap) * 0.5))
	}
	if gap := m.height - boxH; gap > 0 {
		top = int(math.Round(float64(gap) * 0.5))
	}
	return box, left, top
}

// colmanItemAt maps a screen position to a column row of the manager box, or
// -1. Layout inside the box: border(1) + padding(1) + title(1) + blank(1),
// then one row per column.
func (m Model) colmanItemAt(x, y int) int {
	box, left, top := m.colmanBox()
	if x < left || x >= left+lipgloss.Width(box) {
		return -1
	}
	idx := y - top - 4
	if idx < 0 || idx >= len(m.columns) {
		return -1
	}
	return idx
}

// handleColmanMouse implements drag reordering: pressing a row grabs it, and
// motion while the button is held moves the column to the row under the
// pointer; releasing drops it. Motion events arrive only while a button is
// down in cell-motion mode.
func (m *Model) handleColmanMouse(event tea.MouseEvent) (tea.Model, tea.Cmd) {
	if m.colmanAdding {
		return m, nil
	}
	switch event.Action {
	case tea.MouseActionPress:
		if event.Button != tea.MouseButtonLeft {
			return m, nil
		}
		if idx := m.colmanItemAt(event.X, event.Y); idx >= 0 {
			m.colSel = idx
			m.colmanDragging = true
		}
	case tea.MouseActionMotion:
		if !m.colmanDragging {
			return m, nil
		}
		// Clamp to the list so dragging past the edges still moves the row
		// to the end, like a list reorder in a GUI.
		_, _, top := m.colmanBox()
		idx := max(0, min(len(m.columns)-1, event.Y-top-4))
		m.moveColumnTo(idx)
	case tea.MouseActionRelease:
		m.colmanDragging = false
	}
	return *m, m.imageRepaint()
}

func (m Model) viewColumnManager() string {
	box, _, _ := m.colmanBox()
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func (m Model) buildColumnManagerBox() string {
	w := min(54, max(34, columnContentWidth(m.width, 1)))
	title := "columns"
	var rows string
	if m.colmanAdding {
		title = "add a column"
		if m.colmanAccount != "" {
			if handle := m.handleForAccount(m.colmanAccount); handle != "" {
				title += " for @" + handle
			}
		} else if len(m.accounts) > 0 {
			title += " (active account)"
		}
		kinds := []struct {
			label string
		}{
			{"for you"},
			{"following"},
			{"bookmarks"},
			{"search (type a query)"},
			{"list (pick one)"},
		}
		for i, kind := range kinds {
			marker := "  "
			style := lipgloss.NewStyle().Foreground(muted)
			if i == m.colmanKindSel {
				marker = "▸ "
				style = lipgloss.NewStyle().Foreground(bright)
			}
			rows += marker + style.Render(fmt.Sprintf("%d  %s", i+1, kind.label)) + "\n"
		}
		rows += "\n" + lipgloss.NewStyle().Foreground(muted).Render("enter add · @ account · esc back")
	} else {
		for i := range m.columns {
			c := &m.columns[i]
			label := m.columnFeedLabel(c, w-16)
			if c.accountID != "" {
				if handle := m.handleForAccount(c.accountID); handle != "" {
					label = "@" + handle + "  " + label
				}
			}
			marker := "  "
			style := lipgloss.NewStyle().Foreground(muted)
			if i == m.colSel {
				marker = "▸ "
				style = lipgloss.NewStyle().Foreground(bright)
			}
			rows += marker + style.Render(fmt.Sprintf("%d  %s", i+1, label)) + "\n"
		}
		footer := m.toast
		if footer != "" {
			footer = m.renderToast()
		} else {
			footer = "↑↓ select · ←/→ or drag move · a add · e edit · d delete · u undo"
			if w >= 48 {
				footer += " · s save"
			}
			footer += " · esc back"
		}
		rows += "\n" + lipgloss.NewStyle().Foreground(muted).Render(footer)
	}
	body := lipgloss.NewStyle().Foreground(pink).Bold(true).Render(title) + "\n\n" + rows
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lavender).
		Padding(1, 2).Width(w - 6).Render(body)
}
