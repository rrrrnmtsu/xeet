package timeline

// Thread mode: the conversation opened with enter from the feed. It reuses the
// feed's rendering and post actions; what lives here is the reply tree itself
// -- fetching a TweetDetail page, resolving each reply's depth, and moving
// through the result.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/melqtx/xeet/pkg/api"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

func fetchThread(parent context.Context, accountID, tweetID, cursor string, more bool, seq, colID int) tea.Cmd {
	return func() tea.Msg {
		mgr, err := openRequestConfigManager()
		if err != nil {
			return threadMsg{rootID: tweetID, seq: seq, colID: colID, err: err, more: more}
		}
		cfg, err := loadRequestConfig(mgr, accountID)
		if err != nil {
			return threadMsg{rootID: tweetID, seq: seq, colID: colID, err: err, more: more}
		}
		ctx, cancel := context.WithTimeout(parent, 40*time.Second)
		defer cancel()
		client := api.NewWebClient(cfg)
		page, err := client.FetchTweetDetail(ctx, tweetID, cursor, 40)
		if err == nil && !more && page != nil && len(page.Ancestors) == 0 &&
			len(page.Posts) > 0 && page.Posts[0].InReplyToID != "" {
			// X omitted the parent chain; walk up so the thread still shows
			// what the focal post was answering.
			page.Ancestors = client.FetchAncestors(ctx, page.Posts[0].TimelinePost, 3)
		}
		if client.ApplyRefreshedQueryIDs(cfg) {
			_ = mgr.SaveQueryIDs(cfg)
		}
		return threadMsg{rootID: tweetID, seq: seq, colID: colID, page: page, err: err, more: more}
	}
}

func (m *Model) requestThread(cursor string, more bool) tea.Cmd {
	c := m.cur()
	c.threadSeq++
	return fetchThread(m.requestContext(), c.accountID, c.threadRootID, cursor, more, c.threadSeq, c.id)
}

// ThreadWatchInterval is how often an open thread re-reads its first page
// silently to notice new replies. Applying them is left to R, so a watch hit
// never moves what the user is reading. The timeline command's
// --watch-interval flag overrides it.
var ThreadWatchInterval = 30 * time.Second

type threadWatchTickMsg struct {
	colID  int
	rootID string
}

func threadWatchTick(colID int, rootID string) tea.Cmd {
	return tea.Tick(ThreadWatchInterval, func(time.Time) tea.Msg {
		return threadWatchTickMsg{colID: colID, rootID: rootID}
	})
}

type threadProbeMsg struct {
	colID  int
	rootID string
	ids    map[string]bool
	err    error
}

// probeThread fetches the first page of a thread without touching the
// displayed state, so the watch can compare it against what is on screen.
func probeThread(parent context.Context, accountID, tweetID string, colID int) tea.Cmd {
	return func() tea.Msg {
		mgr, err := openRequestConfigManager()
		if err != nil {
			return threadProbeMsg{colID: colID, rootID: tweetID, err: err}
		}
		cfg, err := loadRequestConfig(mgr, accountID)
		if err != nil {
			return threadProbeMsg{colID: colID, rootID: tweetID, err: err}
		}
		ctx, cancel := context.WithTimeout(parent, 40*time.Second)
		defer cancel()
		client := api.NewWebClient(cfg)
		page, err := client.FetchTweetDetail(ctx, tweetID, "", 40)
		if client.ApplyRefreshedQueryIDs(cfg) {
			_ = mgr.SaveQueryIDs(cfg)
		}
		msg := threadProbeMsg{colID: colID, rootID: tweetID, err: err}
		if err == nil && page != nil {
			msg.ids = make(map[string]bool, len(page.Posts))
			for _, post := range page.Posts {
				msg.ids[post.ID] = true
			}
		}
		return msg
	}
}

func (m Model) applyThreadPage(msg threadMsg, repaint bool) (tea.Model, tea.Cmd) {
	c := m.columnByID(msg.colID)
	if c == nil || msg.rootID != c.threadRootID || msg.seq != c.threadSeq {
		return m, nil
	}
	c.threadLoading = false
	c.threadMore = false
	if msg.err != nil {
		c.threadErr = msg.err
		return m, nil
	}
	c.threadErr = nil
	selectedID := ""
	if c.selected >= 0 && c.selected < len(c.threadPosts) {
		selectedID = c.threadPosts[c.selected].ID
	}
	seen := map[string]bool{}
	var merged []api.ConversationPost
	if msg.more {
		merged = append(merged, c.threadPosts...)
		for _, post := range merged {
			seen[post.ID] = true
		}
	}
	for _, post := range c.resolveConversationPosts(msg.page) {
		if !seen[post.ID] {
			merged = append(merged, post)
			seen[post.ID] = true
		}
	}
	// X can omit the focal post from a refresh while still returning replies.
	// The conversation must always keep its root: without it a refresh would
	// silently turn the thread into a list of orphaned replies.
	if !seen[c.threadRootID] {
		if root, ok := c.threadRootPost(); ok {
			merged = append([]api.ConversationPost{root}, merged...)
		}
	}
	c.threadPosts = merged
	c.normalizeThreadDepths()
	if len(msg.page.Ancestors) > 0 {
		// Continuation pages may omit the parent chain, so an empty list
		// leaves what the first page supplied in place.
		c.threadAncestors = msg.page.Ancestors
	}
	c.threadWatchSeen = 0
	c.threadCursor = msg.page.Cursor
	c.selected = indexOfConversationPost(c.threadPosts, selectedID)
	if c.selected < 0 {
		c.selected = 0
	}
	if repaint && c == m.cur() {
		m.syncViewport()
		m.keepSelectedVisible()
		return m, m.imageRepaint(m.requestPreviews())
	}
	return m, nil
}

func (c *column) threadRootPost() (api.ConversationPost, bool) {
	for _, post := range c.threadPosts {
		if post.ID == c.threadRootID {
			post.Depth = 0
			return post, true
		}
	}
	return api.ConversationPost{}, false
}

func (c *column) resolveConversationPosts(page *api.ConversationPage) []api.ConversationPost {
	resolved := append([]api.ConversationPost(nil), page.Posts...)
	depths := make(map[string]int, len(c.threadPosts)+len(resolved))
	for _, post := range c.threadPosts {
		depths[post.ID] = post.Depth
	}
	for _, post := range resolved {
		depths[post.ID] = post.Depth
	}
	pending := append([]api.TimelinePost(nil), page.Unresolved...)
	for len(pending) > 0 {
		progress := false
		next := pending[:0]
		for _, post := range pending {
			parentDepth, ok := depths[post.InReplyToID]
			if !ok {
				next = append(next, post)
				continue
			}
			depth := parentDepth + 1
			resolved = append(resolved, api.ConversationPost{TimelinePost: post, Depth: depth})
			depths[post.ID] = depth
			progress = true
		}
		if !progress {
			break
		}
		pending = next
	}
	return resolved
}

func (c *column) normalizeThreadDepths() {
	byID := make(map[string]api.ConversationPost, len(c.threadPosts))
	for _, post := range c.threadPosts {
		byID[post.ID] = post
	}
	for i := range c.threadPosts {
		if c.threadPosts[i].ID == c.threadRootID {
			c.threadPosts[i].Depth = 0
			continue
		}
		depth := 1
		parent := c.threadPosts[i].InReplyToID
		visited := map[string]bool{c.threadPosts[i].ID: true}
		for parent != "" && parent != c.threadRootID && !visited[parent] {
			visited[parent] = true
			ancestor, ok := byID[parent]
			if !ok {
				break
			}
			parent = ancestor.InReplyToID
			depth++
		}
		c.threadPosts[i].Depth = depth
	}
}

func (m Model) updateThread(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if m.cur().threadLoading || m.cur().threadMore || m.zoomLoading() {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
	case pageMsg:
		return m.applyFeedPage(msg)
	case threadMsg:
		return m.applyThreadPage(msg, true)
	case likeMsg:
		return m, m.applyLikeResult(msg)
	case previewMsg:
		return m, m.applyPreview(msg)
	case actionMsg:
		if msg.err != nil {
			return m, m.showError(msg.err.Error())
		}
		return m, m.showSuccess(msg.message)
	case threadWatchTickMsg:
		if m.mode != modeThread || msg.colID != m.cur().id || msg.rootID != m.cur().threadRootID {
			return m, nil
		}
		c := m.cur()
		next := threadWatchTick(c.id, c.threadRootID)
		if c.threadLoading || c.threadMore || c.threadErr != nil {
			return m, next
		}
		return m, tea.Batch(probeThread(m.requestContext(), c.accountID, c.threadRootID, c.id), next)
	case threadProbeMsg:
		c := m.cur()
		if m.mode != modeThread || msg.colID != c.id || msg.rootID != c.threadRootID ||
			msg.err != nil || msg.ids == nil {
			return m, nil
		}
		known := make(map[string]bool, len(c.threadPosts))
		for _, post := range c.threadPosts {
			known[post.ID] = true
		}
		fresh := 0
		for id := range msg.ids {
			if !known[id] {
				fresh++
			}
		}
		// Toast only when the count grows: the same pending replies would
		// otherwise re-toast every watch tick until the user refreshes.
		if fresh > 0 && fresh > c.threadWatchSeen {
			c.threadWatchSeen = fresh
			return m, m.showInfo(fmt.Sprintf("%d new replies · R to refresh", fresh))
		}
		return m, nil
	case tea.MouseMsg:
		// The thread view renders the same post blocks, so it gets the same
		// pointer interactions as the feed.
		return m.handleMouse(tea.MouseEvent(msg))
	}

	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch key.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.mode = modeFeed
		m.cur().selected = m.cur().feedSelected
		m.cur().threadSeq++
		m.cur().threadRootID = ""
		m.cur().threadAncestors = nil
		m.cur().expanded = false
		m.cur().threadLoading = false
		m.cur().threadMore = false
		// An expired session affects every request, not just this thread.
		// Hand the error to the feed so its reconnect flow stays reachable.
		if errors.Is(m.cur().threadErr, api.ErrSessionExpired) {
			m.cur().err = m.cur().threadErr
		}
		m.cur().threadErr = nil
		m.syncViewport()
		m.keepSelectedVisible()
		return m, m.imageRepaint()
	case "a":
		if errors.Is(m.cur().threadErr, api.ErrSessionExpired) {
			m.action = Action{Kind: ActionAuthenticate}
			return m, tea.Quit
		}
	case "ctrl+l":
		m.syncViewport()
		return m, func() tea.Msg { return tea.ClearScreen() }
	case "?", "f1":
		m.help = true
		return m, m.imageRepaint()
	case "j", "down":
		m.moveThreadSelection(m.cur().selected + 1)
		return m, m.imageRepaint(m.requestPreviews(), m.maybeLoadMoreThread())
	case "k", "up":
		m.moveThreadSelection(m.cur().selected - 1)
		return m, m.imageRepaint(m.requestPreviews())
	case "ctrl+d":
		m.moveThreadSelection(m.cur().selected + 5)
		return m, m.imageRepaint(m.requestPreviews(), m.maybeLoadMoreThread())
	case "ctrl+u":
		m.moveThreadSelection(m.cur().selected - 5)
		return m, m.imageRepaint(m.requestPreviews())
	case "g", "home":
		m.moveThreadSelection(0)
		return m, m.imageRepaint(m.requestPreviews())
	case "G", "end":
		m.moveThreadSelection(len(m.cur().threadPosts) - 1)
		return m, m.imageRepaint(m.requestPreviews(), m.maybeLoadMoreThread())
	case "R", "ctrl+r":
		m.cur().threadLoading = true
		m.cur().threadMore = false
		m.cur().threadErr = nil
		return m, m.imageRepaint(tea.Batch(m.spinner.Tick, m.requestThread("", false)))
	case "r":
		if post, ok := m.currentPost(); ok {
			return m.beginReply(post)
		}
	case "/":
		return m, m.beginSearch()
	case "enter", " ", "e":
		m.cur().expanded = !m.cur().expanded
		m.syncViewport()
		m.ensureSelectedVisible()
		return m, m.imageRepaint()
	case "o":
		return m, m.openSelected()
	case "A":
		return m, m.showAltText()
	case "i":
		return m, m.zoomSelected()
	case "p":
		return m, m.openParentThread()
	case "l":
		return m, m.toggleSelectedLike()
	case "y":
		return m, m.copySelectedLink()
	}
	return m, nil
}

// openParentThread re-roots the view on the nearest ancestor when X supplied
// (or backfill found) one, keeping the grandparents already known as the new
// thread's context.
func (m *Model) openParentThread() tea.Cmd {
	c := m.cur()
	ancestors := c.threadAncestors
	if len(ancestors) == 0 {
		return m.showInfo("no parent thread known")
	}
	parent := ancestors[len(ancestors)-1]
	cmd := m.openThreadRoot(parent.TimelinePost)
	m.cur().threadAncestors = append([]api.ConversationPost(nil), ancestors[:len(ancestors)-1]...)
	return cmd
}

func (m *Model) moveThreadSelection(target int) {
	if len(m.cur().threadPosts) == 0 {
		return
	}
	m.cur().selected = max(0, min(len(m.cur().threadPosts)-1, target))
	m.cur().expanded = false
	m.toast = ""
	m.syncViewport()
	m.ensureSelectedVisible()
}

func (m *Model) maybeLoadMoreThread() tea.Cmd {
	if len(m.cur().threadPosts) > 0 && m.cur().selected >= len(m.cur().threadPosts)-5 && m.cur().threadCursor != "" && !m.cur().threadLoading && !m.cur().threadMore {
		m.cur().threadMore = true
		return tea.Batch(m.spinner.Tick, m.requestThread(m.cur().threadCursor, true))
	}
	return nil
}

func indexOfConversationPost(posts []api.ConversationPost, id string) int {
	if id == "" {
		return 0
	}
	for i := range posts {
		if posts[i].ID == id {
			return i
		}
	}
	return -1
}
