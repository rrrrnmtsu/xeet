package timeline

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/melqtx/xeet/pkg/api"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func (m Model) View() string {
	if m.width <= 0 {
		return "loading…"
	}
	if m.help {
		return m.viewHelp()
	}
	if m.altText {
		return m.viewAltText()
	}
	if m.zoom {
		return m.viewZoom()
	}
	base := m.baseView()
	if m.menu {
		return m.overlayMenu(base)
	}
	return base
}

// baseView is the frame the overlays sit on: the feed, thread, or one of the
// input screens.
func (m Model) baseView() string {
	if m.mode == modeSearch {
		return m.viewSearch()
	}
	if m.mode == modeListPicker {
		return m.viewListPicker()
	}
	if m.mode == modeColumns {
		return m.viewColumnManager()
	}
	if m.mode == modeReply {
		return m.viewReply()
	}
	if m.mode == modeThread {
		return m.viewThread()
	}
	if len(m.columns) > 1 {
		return m.viewColumns()
	}

	footer := m.footer()
	if m.cur().loading && len(m.cur().posts) == 0 {
		center := lipgloss.Place(m.cur().viewport.Width, m.cur().viewport.Height, lipgloss.Center, lipgloss.Center,
			lipgloss.NewStyle().Foreground(lavender).Render(m.spinner.View()+" gathering xeets…"))
		return m.shell(center, footer)
	}
	if m.cur().err != nil && len(m.cur().posts) == 0 {
		center := lipgloss.Place(m.cur().viewport.Width, m.cur().viewport.Height, lipgloss.Center, lipgloss.Center,
			lipgloss.NewStyle().Foreground(red).Width(max(20, m.cur().viewport.Width-8)).Align(lipgloss.Center).
				Render("the cat lost the timeline\n\n"+m.cur().err.Error()))
		return m.shell(center, m.errorFooter(true))
	}
	return m.shell(m.cur().viewport.View(), footer)
}

func (m Model) viewColumns() string {
	layout := m.layout()
	first, count, width := layout.first, layout.count, layout.width
	blocks := make([]string, 0, count)
	for index := first; index < first+count; index++ {
		c := &m.columns[index]
		center := c.viewport.View()
		switch {
		case c.loading && len(c.posts) == 0:
			center = lipgloss.Place(width, c.viewport.Height, lipgloss.Center, lipgloss.Center,
				lipgloss.NewStyle().Foreground(lavender).Render(m.spinner.View()+" gathering xeets…"))
		case c.err != nil && len(c.posts) == 0:
			center = lipgloss.Place(width, c.viewport.Height, lipgloss.Center, lipgloss.Center,
				lipgloss.NewStyle().Foreground(red).Width(max(20, width-8)).Align(lipgloss.Center).
					Render("the cat lost the timeline\n\n"+c.err.Error()))
		}
		block := m.columnHeader(c, width, index == m.focus) + "\n" + center
		blocks = append(blocks, block)
	}

	joined := m.joinColumns(blocks, first, width)
	totalWidth := layout.width*layout.count + columnGutter*(layout.count-1)
	hidden := len(m.columns) - count
	footer := m.footerAtWidth(width)
	if hidden > 0 {
		footer = m.footerWithHiddenColumns(width, hidden, footer)
	}
	body := m.screenHeader(totalWidth) + "\n" + joined + "\n" +
		lipgloss.NewStyle().Foreground(muted).Width(totalWidth).Align(lipgloss.Center).Render(footer)
	return lipgloss.NewStyle().MarginLeft(layout.left).Render(body)
}

// joinColumns lays the panes side by side with a muted divider running
// through the gutter, so at a glance every post belongs to a visible column.
// The divider keeps the gutter's exact width and each block keeps its own
// width, so the layout math the mouse hit-testing relies on is untouched.
func (m Model) joinColumns(blocks []string, first, width int) string {
	if len(blocks) <= 1 {
		if len(blocks) == 1 {
			return blocks[0]
		}
		return ""
	}
	height := m.columns[first].viewport.Height + 1 // one header row + the viewport
	bar := lipgloss.NewStyle().Foreground(muted).Render("│")
	spacer := lipgloss.NewStyle().Foreground(muted).Render(" ")
	dividerLines := make([]string, 0, height)
	for i := 0; i < height; i++ {
		dividerLines = append(dividerLines, bar+spacer)
	}
	divider := strings.Join(dividerLines, "\n")
	parts := make([]string, 0, len(blocks)*2-1)
	for i, block := range blocks {
		parts = append(parts, block)
		if i < len(blocks)-1 {
			parts = append(parts, divider)
		}
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

func (m Model) shell(center, footer string) string {
	w := m.contentWidth()
	if m.mode != modeFeed {
		w = columnContentWidth(m.width, 1)
	}
	body := m.header(w) + "\n\n" + center + "\n" +
		lipgloss.NewStyle().Foreground(muted).Width(w).Align(lipgloss.Center).Render(footer)
	// Keep two columns clear on the right. Filling the terminal's final column
	// triggers autowrap in multiplexers such as Zellij and corrupts frame diffs.
	left := max(0, (m.width-w)/2)
	return lipgloss.NewStyle().MarginLeft(left).Render(body)
}

const columnGutter = 2

// columnContentWidth deliberately keeps all feed columns equal-width: the
// post-ID-keyed previews map depends on that invariant. Unequal panes would
// require per-column previews to avoid alternating width-based refetches.
func columnContentWidth(totalWidth, ncols int) int {
	ncols = max(1, ncols)
	usable := totalWidth - 4
	width := (usable - columnGutter*(ncols-1)) / ncols
	return min(76, max(30, width))
}

func (m Model) contentWidth() int {
	return columnContentWidth(m.width, len(m.columns))
}

func (m Model) visibleColumnRange() (int, int) {
	configured := len(m.columns)
	if configured == 0 {
		return 0, 0
	}
	usable := max(0, m.width-4)
	count := min(configured, max(1, usable/32))
	first := min(max(0, m.focus-count+1), configured-count)
	return first, count
}

func (m Model) visibleColumnWidth() int {
	_, count := m.visibleColumnRange()
	return columnContentWidth(m.width, count)
}

func (m Model) header(width int) string {
	c := m.cur()
	status := m.columnStatus(c, width)
	if account := m.activeAccountLabel(); account != "" {
		status = truncateRunes(account+" · "+status, max(9, width-12))
	}
	return m.catHeader(c, width, status)
}

func (m Model) columnHeader(c *column, width int, focused bool) string {
	status := m.columnFeedLabel(c, width)
	if focused {
		return lipgloss.NewStyle().
			Foreground(bright).
			Background(blue).
			Bold(true).
			Width(width).
			Render("▸ " + status)
	}
	return lipgloss.NewStyle().
		Foreground(muted).
		Width(width).
		Render("  " + status)
}

func (m Model) columnFeedLabel(c *column, width int) string {
	status := "for you"
	switch c.feed {
	case FeedForYou:
		status = "for you"
	case FeedFollowing:
		status = "following"
	case FeedBookmarks:
		status = "bookmarks"
	case FeedSearch:
		status = truncateRunes("search: "+c.searchQuery, max(9, width-12))
	case FeedList:
		status = truncateRunes("List: "+c.listName, max(9, width-12))
	}
	return status
}

func (m Model) columnStatus(c *column, width int) string {
	status := m.columnFeedLabel(c, width)
	if m.mode == modeThread {
		status = "replies"
		if root, ok := c.threadRootPost(); ok && root.Handle != "" {
			status = truncateRunes("replies to @"+root.Handle, max(9, width-12))
		}
	}
	if m.mode == modeThread && (c.threadLoading || c.threadMore) {
		status = m.spinner.View() + " loading replies"
	} else if c.refreshing {
		status = m.spinner.View() + " refreshing"
	} else if c.loadingMore {
		status = m.spinner.View() + " loading more"
	}
	return status
}

func (m Model) screenHeader(width int) string {
	return m.catHeader(m.cur(), width, m.activeAccountLabel())
}

func (m Model) catHeader(c *column, width int, status string) string {
	face := "( o.o )"
	if c.err != nil || (m.mode == modeThread && c.threadErr != nil) {
		face = "( >.< )"
	}
	secondLine := lipgloss.NewStyle().Foreground(pink).Render(face)
	if status != "" {
		secondLine += lipgloss.NewStyle().Foreground(muted).Render("   " + status)
	}
	cat := lipgloss.NewStyle().Foreground(pink).Render(" /\\_/\\") +
		lipgloss.NewStyle().Foreground(blue).Bold(true).Render("   xeet") + "\n" +
		secondLine
	return lipgloss.NewStyle().Width(width).Render(cat)
}

func (m Model) footer() string {
	return m.footerAtWidth(m.contentWidth())
}

func (m Model) renderToast() string {
	color := yellow
	switch m.toastKind {
	case toastSuccess:
		color = green
	case toastError:
		color = red
	}
	return lipgloss.NewStyle().Foreground(color).Bold(true).Render(m.toast)
}

func (m Model) footerAtWidth(width int) string {
	if m.toast != "" {
		// Toasts replace the hint line for a few seconds; the color carries
		// the outcome (green success, yellow info, red error) so the moment
		// it appears is findable in the corner of the eye.
		return m.renderToast()
	}
	if m.cur().err != nil {
		return m.errorFooter(false)
	}
	position := 0
	if len(m.cur().posts) > 0 {
		position = m.cur().selected + 1
	}
	counter := lipgloss.NewStyle().Foreground(bright).Bold(true).
		Render(fmt.Sprintf("%d/%d", position, len(m.cur().posts)))
	hints := lipgloss.NewStyle().Foreground(muted)
	if width < 50 || len(m.cur().posts) == 0 {
		return counter + hints.Render("  ·  ? help")
	}
	if m.cur().expanded {
		return counter + hints.Render(" · e collapse · o browser · ? help")
	}
	return counter + hints.Render(" · enter replies · e read · r reply · X columns · ? help")
}

func (m Model) footerWithHiddenColumns(width, hidden int, base string) string {
	note := fmt.Sprintf("+%d more (widen terminal)", hidden)
	if lipgloss.Width(base)+3+lipgloss.Width(note) <= width {
		return base + " · " + note
	}
	position := 0
	if len(m.cur().posts) > 0 {
		position = m.cur().selected + 1
	}
	compact := fmt.Sprintf("%d/%d · %s", position, len(m.cur().posts), note)
	if lipgloss.Width(compact) <= width {
		return compact
	}
	return note
}

func (m Model) errorFooter(includeQuit bool) string {
	action := lipgloss.NewStyle().Foreground(red).Bold(true)
	parts := []string{action.Render("R retry")}
	if errors.Is(m.cur().err, api.ErrSessionExpired) {
		parts = append([]string{action.Render("a reconnect")}, parts...)
	}
	if includeQuit {
		parts = append(parts, lipgloss.NewStyle().Foreground(muted).Render("q quit"))
	}
	return strings.Join(parts, "  ·  ")
}

func (m Model) viewThread() string {
	footer := m.threadFooter()
	if m.cur().threadLoading && len(m.cur().threadPosts) <= 1 {
		center := lipgloss.Place(m.cur().viewport.Width, m.cur().viewport.Height, lipgloss.Center, lipgloss.Center,
			lipgloss.NewStyle().Foreground(lavender).Render(m.spinner.View()+" gathering replies…"))
		return m.shell(center, footer)
	}
	// The thread opens pre-seeded with the focal post, so a fetch failure
	// almost never leaves the list empty. Show the error over the posts we
	// have instead of hiding it behind a bare retry footer.
	if m.cur().threadErr != nil {
		center := lipgloss.Place(m.cur().viewport.Width, m.cur().viewport.Height, lipgloss.Center, lipgloss.Center,
			lipgloss.NewStyle().Foreground(red).Width(max(20, m.cur().viewport.Width-8)).Align(lipgloss.Center).
				Render("the cat lost the replies\n\n"+m.cur().threadErr.Error()))
		return m.shell(center, footer)
	}
	return m.shell(m.cur().viewport.View(), footer)
}

func (m Model) threadFooter() string {
	if m.toast != "" {
		return m.renderToast()
	}
	if m.cur().threadErr != nil {
		action := lipgloss.NewStyle().Foreground(red).Bold(true)
		parts := []string{action.Render("R retry")}
		if errors.Is(m.cur().threadErr, api.ErrSessionExpired) {
			parts = append([]string{action.Render("a reconnect")}, parts...)
		}
		parts = append(parts, lipgloss.NewStyle().Foreground(muted).Render("esc back"))
		return strings.Join(parts, "  ·  ")
	}
	position := 0
	if len(m.cur().threadPosts) > 0 {
		position = m.cur().selected + 1
	}
	counter := lipgloss.NewStyle().Foreground(bright).Bold(true).
		Render(fmt.Sprintf("%d/%d", position, len(m.cur().threadPosts)))
	return counter + lipgloss.NewStyle().Foreground(muted).Render(" · r reply · e read · esc back · ? help")
}

func (m Model) renderThreadContent() (string, []int, []int) {
	width := columnContentWidth(m.width, 1)
	if len(m.cur().threadPosts) == 0 {
		return lipgloss.NewStyle().Foreground(muted).Width(width).Align(lipgloss.Center).Render("no replies yet · press r to start one"), nil, nil
	}
	handles := make(map[string]string, len(m.cur().threadPosts))
	for _, item := range m.cur().threadPosts {
		handles[item.ID] = item.Handle
	}
	pieces := make([]string, 0, 2*len(m.cur().threadPosts)+1)
	starts := make([]int, 0, len(m.cur().threadPosts))
	ends := make([]int, 0, len(m.cur().threadPosts))
	line := 0
	if context := m.threadAncestorContext(width); context != "" {
		pieces = append(pieces, context)
		line += lipgloss.Height(context)
	}
	for i, item := range m.cur().threadPosts {
		// The gap between posts carries this post's ancestor rails so the
		// conversation reads as one unbroken line down the left.
		if i > 0 {
			pieces = append(pieces, threadSpacer(item.Depth))
			line++
		}
		block := m.renderPostForColumn(m.cur(), item.TimelinePost, i == m.cur().selected, true, item.Depth, width, true)
		if context := m.replyContext(i, handles); context != "" {
			block = context + "\n" + block
		}
		height := lipgloss.Height(block)
		starts = append(starts, line)
		ends = append(ends, line+height-1)
		pieces = append(pieces, block)
		line += height
	}
	return strings.Join(pieces, "\n"), starts, ends
}

// threadAncestorContext summarizes the parent chain above the focal post as
// muted one-liners, so a thread opened from a reply shows what it is answering.
// The chain is capped at the three nearest ancestors; anything older collapses
// into a count. The returned block ends with a blank line separating it from
// the posts, and is empty when the focal post is a root.
func (m Model) threadAncestorContext(width int) string {
	ancestors := m.cur().threadAncestors
	if len(ancestors) == 0 {
		return ""
	}
	shown := ancestors
	overflow := 0
	if len(shown) > 3 {
		overflow = len(shown) - 3
		shown = shown[len(shown)-3:]
	}
	quiet := lipgloss.NewStyle().Foreground(muted)
	lines := make([]string, 0, len(shown)+2)
	if overflow > 0 {
		lines = append(lines, quiet.Render(fmt.Sprintf("↰ %d earlier posts", overflow)))
	}
	for _, ancestor := range shown {
		snippet := strings.Join(strings.Fields(ancestor.Text), " ")
		snippet = ansi.Truncate(snippet, max(10, width-18), "…")
		lines = append(lines, quiet.Render(fmt.Sprintf("↰ @%s: %s", ancestor.Handle, snippet)))
	}
	lines = append(lines, "")
	return strings.Join(lines, "\n")
}

const (
	// maxRailDepth caps how far replies step to the right. A long chain keeps
	// rendering at the deepest rail rather than walking off the frame.
	maxRailDepth = 3
	// feedDepth marks a post that belongs to no conversation. A thread's focal
	// post is depth zero and still carries a rail, since its replies hang from
	// it; a feed post carries none.
	feedDepth = -1
)

func railLevels(depth int) int { return min(max(0, depth), maxRailDepth) }

// railBar is one two-column rail level: the line a post's replies hang from.
func railBar() string { return lipgloss.NewStyle().Foreground(muted).Render("│") + " " }

// threadRail is the prefix every line of a post carries: one rail level for
// each ancestor, then the post's own marker -- the selection bar when it is
// selected, otherwise the rail its own replies will hang from.
func threadRail(depth int, selected bool) string {
	own := railBar()
	if depth == feedDepth {
		own = "  "
	}
	if selected {
		own = lipgloss.NewStyle().Foreground(selectionAccent(depth)).Render("▎") + " "
	}
	return strings.Repeat(railBar(), railLevels(depth)) + own
}

// threadSpacer fills the gap above a post with its ancestors' rails, so the
// conversation's line survives the blank row between two posts.
func threadSpacer(depth int) string {
	levels := railLevels(depth)
	if levels == 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat(railBar(), levels), " ")
}

// selectionAccent separates a reply's selection bar from the focal post's, so
// the color says whether the cursor sits on the conversation's root or in it.
func selectionAccent(depth int) lipgloss.Color {
	if depth > 0 {
		return lavender
	}
	return blue
}

// replyContext names the parent of a reply the rail cannot place: one whose
// parent is not the post directly above it, or one nested past maxRailDepth,
// where every further level draws at the same indent.
func (m Model) replyContext(index int, handles map[string]string) string {
	item := m.cur().threadPosts[index]
	if index == 0 || item.Depth <= 1 {
		return ""
	}
	if item.InReplyToID == m.cur().threadPosts[index-1].ID && item.Depth <= maxRailDepth {
		return ""
	}
	handle := handles[item.InReplyToID]
	if handle == "" {
		return ""
	}
	return threadRail(item.Depth, false) +
		lipgloss.NewStyle().Foreground(muted).Render("↳ @"+handle)
}

func (m Model) renderFeedContent() (string, []int, []int) {
	return m.renderFeedColumnContent(m.cur(), m.contentWidth(), true)
}

func (m Model) renderFeedColumnContent(c *column, width int, focused bool) (string, []int, []int) {
	if len(c.posts) == 0 {
		return lipgloss.NewStyle().Foreground(muted).Width(width).Align(lipgloss.Center).Render("the timeline is quiet"), nil, nil
	}
	blocks := make([]string, 0, len(c.posts))
	starts := make([]int, 0, len(c.posts))
	ends := make([]int, 0, len(c.posts))
	line := 0
	for i, post := range c.posts {
		showImage := abs(i-c.selected) <= inlineImageRadius
		if m.imageMode == imageModeNative || m.imageMode == imageModeWezTerm {
			// Native previews are cheap escape sequences rather than large ANSI
			// mosaics. Keep cached images in the feed so they do not disappear as
			// soon as the selection moves away from their post.
			showImage = true
		}
		block := m.renderPostForColumn(c, post, i == c.selected, showImage, feedDepth, width, focused)
		height := lipgloss.Height(block)
		starts = append(starts, line)
		ends = append(ends, line+height-1)
		blocks = append(blocks, block)
		line += height
		if i < len(c.posts)-1 {
			line++
		}
	}
	return strings.Join(blocks, "\n\n"), starts, ends
}

// renderPostForColumn draws one post at the given width. depth is its place in a
// conversation: feedDepth in the timeline, zero for a thread's focal post, and
// deeper for each reply level, which shifts the whole block right behind its
// rail. focused dims the post when it belongs to a column that is not in focus.
func (m Model) renderPostForColumn(c *column, post api.TimelinePost, selected, nearSelection bool, depth, width int, focused bool) string {
	name := post.AuthorName
	if name == "" {
		name = "someone"
	}
	when := relativeTime(post.CreatedAt)

	// Readability comes from hierarchy, not from dimming the feed: body text
	// stays at the terminal's default color, metadata (handle, time, counts)
	// carries the muted tone, and the selection anchors with the bar, a bold
	// body, and a name chip rather than by graying everything else out.
	nameStyle := lipgloss.NewStyle().Bold(true)
	var bodyStyle *lipgloss.Style
	handleColor := muted
	gutter := threadRail(depth, selected)
	if selected && focused {
		// The name chip: blue background hugging the glyphs, no extra spaces
		// around it, so the header line's metrics match unselected posts and
		// the rail/indent stays pixel-stable across selection moves.
		nameStyle = lipgloss.NewStyle().Foreground(bright).Background(blue).Bold(true)
		styled := lipgloss.NewStyle().Foreground(bright).Bold(true)
		bodyStyle = &styled
	} else if selected {
		nameStyle = lipgloss.NewStyle().Foreground(muted).Bold(true)
		gutter = strings.Repeat(railBar(), railLevels(depth)) +
			lipgloss.NewStyle().Foreground(muted).Render("▎") + " "
	}
	namePart := nameStyle.Render(name)
	header := gutter + namePart + "  " +
		lipgloss.NewStyle().Foreground(handleColor).Render("@"+post.Handle)
	if when != "" {
		header += lipgloss.NewStyle().Foreground(muted).Render(" · " + when)
	}
	header = ansi.Truncate(header, width, "…")

	parts := []string{header}
	indent := gutter + "  "
	// Text wraps inside whatever the rail leaves it, so a deep reply stays in
	// the same frame as the post it answers.
	pad := lipgloss.Width(indent)
	body := cleanText(post.Text)
	if len(post.Media) > 0 {
		body = stripTrailingMediaLink(body)
	}
	if body != "" {
		wrapped := lipgloss.NewStyle().Width(max(12, width-pad)).Render(highlightEntities(body, bodyStyle))
		textLines := strings.Split(wrapped, "\n")
		if !(selected && c.expanded) && len(textLines) > 4 {
			textLines = textLines[:4]
			textLines[3] = ansi.Truncate(textLines[3], max(2, width-pad-2), "…")
		}
		for _, line := range textLines {
			parts = append(parts, indent+line)
		}
	}

	if post.Quoted != nil {
		quotedText := strings.Join(strings.Fields(post.Quoted.Text), " ")
		quoted := fmt.Sprintf("↪ @%s: %s", post.Quoted.Handle, quotedText)
		wrappedQuoted := lipgloss.NewStyle().Width(max(12, width-pad)).Render(quoted)
		quotedLines := strings.Split(wrappedQuoted, "\n")
		if len(quotedLines) > 2 {
			quotedLines = quotedLines[:2]
			quotedLines[1] = ansi.Truncate(quotedLines[1], max(2, width-pad-2), "…")
		}
		quotedStyle := lipgloss.NewStyle().Foreground(muted)
		var quotedBlock strings.Builder
		for i, line := range quotedLines {
			if i > 0 {
				quotedBlock.WriteByte('\n')
			}
			quotedBlock.WriteString(quotedStyle.Render(line))
		}
		parts = append(parts, indent+quotedBlock.String())
	}

	preview, hasPreview := m.previews[post.ID]
	imageShown := false
	if len(post.Media) > 0 && nearSelection && hasPreview {
		imageBlock := ""
		switch {
		case preview.nativePath != "":
			imageBlock = m.nativePreviewBlock(preview)
		case preview.nativeData != "":
			imageBlock = m.wezTermPreviewBlock(preview)
		case preview.content != "":
			imageBlock = preview.content
		case preview.loading && selected:
			parts = append(parts, indent+lipgloss.NewStyle().Foreground(muted).Render("loading image…"))
			imageShown = true
		}
		if imageBlock != "" {
			prefix := imagePrefix(indent, gutter, width, previewColumns(preview))
			parts = append(parts, indent, prefixLines(imageBlock, prefix))
			if len(post.Media) > 1 {
				caption := fmt.Sprintf("▣ 1/%d", len(post.Media))
				if selected {
					caption += " · i zoom"
				}
				parts = append(parts, indent+lipgloss.NewStyle().Foreground(muted).Render(caption))
			}
			parts = append(parts, indent)
			imageShown = true
		}
	}
	if len(post.Media) > 0 && !imageShown {
		chip := mediaChip(post)
		if selected && preview.err != nil {
			chip += " · unavailable"
		}
		parts = append(parts, indent+lipgloss.NewStyle().Foreground(muted).Render(chip))
	}

	parts = append(parts, indent+m.actionLine(post))
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

// imagePrefix keeps a preview inside the frame. Previews are cached per post at
// the width they were fetched, so one loaded in the feed is too wide for the
// same post indented in a thread; the prefix gives up columns rather than let
// the image spill past the right edge and corrupt the frame diff.
func imagePrefix(indent, gutter string, width, columns int) string {
	for _, candidate := range []string{indent, gutter} {
		if columns+lipgloss.Width(candidate) <= width {
			return candidate
		}
	}
	return ""
}

// previewColumns is the width a preview occupies: native protocols report their
// own cell size, while an ANSI mosaic is measured from its rendered rows.
func previewColumns(preview previewState) int {
	if preview.columns > 0 {
		return preview.columns
	}
	return lipgloss.Width(preview.content)
}

// prefixLines carries the post's gutter down every row of a multi-line
// block so the selection bar stays unbroken alongside image previews.
func prefixLines(block, prefix string) string {
	lines := strings.Split(block, "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}

func (m Model) actionLine(post api.TimelinePost) string {
	quiet := lipgloss.NewStyle().Foreground(muted)
	liked := lipgloss.NewStyle().Foreground(pink)

	like := quiet.Render("♡")
	if post.Liked {
		like = liked.Render("♥")
	}
	if post.LikeCount > 0 {
		count := " " + formatCount(post.LikeCount)
		if post.Liked {
			like += liked.Render(count)
		} else {
			like += quiet.Render(count)
		}
	}
	segments := []string{like}
	if post.ReplyCount > 0 {
		segments = append(segments, quiet.Render("↩ "+formatCount(post.ReplyCount)))
	}
	if post.RepostCount > 0 {
		segments = append(segments, quiet.Render("⟳ "+formatCount(post.RepostCount)))
	}
	if views, err := strconv.Atoi(post.ViewCount); err == nil && views > 0 {
		segments = append(segments, quiet.Render(formatCount(views)+" views"))
	}
	return strings.Join(segments, quiet.Render(" · "))
}

func mediaChip(post api.TimelinePost) string {
	switch post.Media[0].Type {
	case "video":
		return "▶ video"
	case "animated_gif":
		return "▶ gif"
	}
	if len(post.Media) == 1 {
		return "▣ image"
	}
	return fmt.Sprintf("▣ %d images", len(post.Media))
}

// highlightEntities colors @mentions, #hashtags, and links on top of the
// base style. A nil base renders words in the terminal's default color —
// the feed's body text, which stays readable while everything around it
// carries the accents.
func highlightEntities(text string, base *lipgloss.Style) string {
	plain := lipgloss.NewStyle()
	baseStyle := plain
	if base != nil {
		baseStyle = *base
	}
	mention := lipgloss.NewStyle().Foreground(blue)
	hashtag := lipgloss.NewStyle().Foreground(lavender)
	link := lipgloss.NewStyle().Foreground(blue).Underline(true)
	words := strings.Fields(text)
	for i, word := range words {
		switch {
		case len(word) > 1 && word[0] == '@':
			words[i] = mention.Render(word)
		case len(word) > 1 && word[0] == '#':
			words[i] = hashtag.Render(word)
		case strings.HasPrefix(word, "https://") || strings.HasPrefix(word, "http://"):
			trimmed := strings.TrimPrefix(strings.TrimPrefix(word, "https://"), "http://")
			words[i] = link.Render(trimmed)
		default:
			words[i] = baseStyle.Render(word)
		}
	}
	return strings.Join(words, " ")
}

// stripTrailingMediaLink removes the t.co link X appends to a post's text
// when its media is attached; the timeline renders the image itself instead.
func stripTrailingMediaLink(text string) string {
	if index := strings.LastIndex(text, " https://t.co/"); index >= 0 && !strings.Contains(text[index+1:], " ") {
		return text[:index]
	}
	if strings.HasPrefix(text, "https://t.co/") && !strings.Contains(text, " ") {
		return ""
	}
	return text
}

func formatCount(value int) string {
	switch {
	case value < 1000:
		return strconv.Itoa(value)
	case value < 1_000_000:
		return compactCount(value, 1000, "k")
	default:
		return compactCount(value, 1_000_000, "m")
	}
}

func compactCount(value, unit int, suffix string) string {
	whole := value / unit
	tenth := (value % unit) * 10 / unit
	if whole >= 10 || tenth == 0 {
		return fmt.Sprintf("%d%s", whole, suffix)
	}
	return fmt.Sprintf("%d.%d%s", whole, tenth, suffix)
}

func (m Model) viewReply() string {
	w := columnContentWidth(m.width, 1)
	title := "replying to @" + m.replyPost.Handle
	original := lipgloss.NewStyle().Foreground(muted).Width(max(20, w-8)).Render(cleanText(m.replyPost.Text))
	originalLines := strings.Split(original, "\n")
	if len(originalLines) > 2 {
		originalLines = originalLines[:2]
		originalLines[1] = truncateRunes(originalLines[1], max(2, w-10)) + "…"
	}

	border := blue
	if m.replyErr != nil {
		border = red
	}
	editor := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).
		Padding(0, 1).Width(w - 4).Render(m.replyEditor.View())
	length := m.replyEditor.Length()
	counterColor := muted
	switch {
	case length >= 280:
		counterColor = red
	case length >= 260:
		counterColor = yellow
	}
	status := lipgloss.NewStyle().Foreground(counterColor).Render(fmt.Sprintf("%d/280", length)) +
		lipgloss.NewStyle().Foreground(muted).Render("    enter reply  ·  alt+enter newline  ·  esc cancel")
	if m.replyPosting {
		status = lipgloss.NewStyle().Foreground(muted).Render(m.spinner.View() + " sending reply…")
	} else if m.replyErr != nil {
		message := m.replyErr.Error()
		var ambiguous *api.AmbiguousPostError
		var automated *api.AutomationBlockedError
		if errors.As(m.replyErr, &ambiguous) {
			message = "X did not confirm this reply; check your profile, then press b"
		} else if errors.As(m.replyErr, &automated) {
			message = "X rejected this reply as suspected automation; press b to try it in X"
		} else if canOpenReplyInX(m.replyErr) {
			message = "X rejected this reply; add more text or press b to try in X"
		}
		status = lipgloss.NewStyle().Foreground(red).Render(message)
	} else if m.replyNotice != "" {
		status = lipgloss.NewStyle().Foreground(muted).Render(m.replyNotice)
	}
	content := lipgloss.NewStyle().Foreground(pink).Bold(true).Render(title) + "\n" +
		strings.Join(originalLines, "\n") + "\n\n" + editor + "\n\n" + status
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
}

func (m Model) viewSearch() string {
	w := columnContentWidth(m.width, 1)
	title := lipgloss.NewStyle().Foreground(pink).Bold(true).Render("search")
	input := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(blue).
		Padding(0, 1).Width(w - 4).Render(m.searchInput.View())
	ranking := "Top"
	if m.searchTargetColumn().searchLatest {
		ranking = "Latest"
	}
	hint := lipgloss.NewStyle().Foreground(muted).Render("enter: search · tab: " + ranking + " (Top/Latest) · esc: cancel")
	content := title + "\n\n" + input + "\n\n" + hint
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
}

func (m Model) viewListPicker() string {
	w := columnContentWidth(m.width, 1)
	title := lipgloss.NewStyle().Foreground(pink).Bold(true).Render("lists")
	var body string
	switch {
	case m.listPickerLoading:
		body = lipgloss.NewStyle().Foreground(lavender).Render(m.spinner.View() + " loading lists…")
	case m.listPickerErr != nil:
		body = lipgloss.NewStyle().Foreground(red).Width(max(20, w-8)).Align(lipgloss.Center).
			Render("couldn't load lists\n\n" + m.listPickerErr.Error())
	case len(m.listPicker) == 0:
		body = lipgloss.NewStyle().Foreground(muted).Render("no lists found")
	default:
		visible := min(len(m.listPicker), max(1, m.height-9))
		start := max(0, m.listPickerSel-visible/2)
		start = min(start, len(m.listPicker)-visible)
		rows := make([]string, 0, visible)
		for index := start; index < start+visible; index++ {
			list := m.listPicker[index]
			marker := "  "
			nameStyle := lipgloss.NewStyle().Foreground(bright)
			if index == m.listPickerSel {
				marker = "› "
				nameStyle = nameStyle.Foreground(blue).Bold(true)
			}
			members := fmt.Sprintf("%d members", list.MemberCount)
			if list.MemberCount == 1 {
				members = "1 member"
			}
			privacy := "public"
			if list.IsPrivate {
				privacy = "private"
			}
			row := marker + nameStyle.Render(list.Name) +
				lipgloss.NewStyle().Foreground(muted).Render(" · "+members+" · "+privacy)
			rows = append(rows, ansi.Truncate(row, max(10, w-8), "…"))
		}
		body = strings.Join(rows, "\n")
	}
	panel := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(blue).
		Padding(0, 1).Width(w - 4).Render(body)
	hintText := "j/k move · enter select · esc cancel"
	if len(m.listPicker) > max(1, m.height-9) {
		hintText = fmt.Sprintf("%d/%d · %s", m.listPickerSel+1, len(m.listPicker), hintText)
	}
	hint := lipgloss.NewStyle().Foreground(muted).Render(hintText)
	content := title + "\n\n" + panel + "\n\n" + hint
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
}

func (m Model) viewZoom() string {
	post, ok := m.currentPost()
	if !ok || len(post.Media) == 0 {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			lipgloss.NewStyle().Foreground(muted).Render("nothing to zoom"))
	}
	preview := m.previews[zoomKey(post.ID)]

	name := post.AuthorName
	if name == "" {
		name = "someone"
	}
	title := lipgloss.NewStyle().Foreground(bright).Bold(true).Render(name) +
		lipgloss.NewStyle().Foreground(blue).Render("  @"+post.Handle)
	title = ansi.Truncate(title, max(20, m.width-4), "…")

	var body string
	switch {
	case preview.nativePath != "":
		body = m.nativePreviewBlock(preview)
	case preview.nativeData != "":
		body = m.wezTermPreviewBlock(preview)
	case preview.content != "":
		body = preview.content
	case preview.loading:
		body = lipgloss.NewStyle().Foreground(lavender).Render(m.spinner.View() + " loading image…")
	case preview.err != nil:
		body = lipgloss.NewStyle().Foreground(red).Render("image unavailable")
	}

	parts := []string{title, "", body}
	if alt := strings.TrimSpace(post.Media[0].AltText); alt != "" {
		parts = append(parts, "", lipgloss.NewStyle().Foreground(muted).
			Render(truncateRunes(alt, max(20, m.width-8))))
	}
	parts = append(parts, "", lipgloss.NewStyle().Foreground(muted).Render("i or esc close"))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
		lipgloss.JoinVertical(lipgloss.Center, parts...))
}

func (m Model) altTextPanelWidth() int {
	return min(64, max(28, m.width-8))
}

func (m Model) altTextVisibleRows() int {
	// Border, padding, title, account, spacer, and footer consume eight rows.
	return max(1, m.height-8)
}

func (m Model) altTextRows() []string {
	post, ok := m.currentPost()
	if !ok {
		return nil
	}
	width := m.altTextPanelWidth() - 6
	var rows []string
	for index, item := range post.Media {
		description := strings.TrimSpace(item.AltText)
		if description == "" {
			description = "No alt text was provided."
		}
		label := fmt.Sprintf("image %d of %d", index+1, len(post.Media))
		rows = append(rows, lipgloss.NewStyle().Foreground(blue).Bold(true).Render(label))
		wrapped := lipgloss.NewStyle().Foreground(bright).Width(width).Render(description)
		rows = append(rows, strings.Split(wrapped, "\n")...)
		if index < len(post.Media)-1 {
			rows = append(rows, "")
		}
	}
	return rows
}

func (m Model) altTextMaxScroll() int {
	return max(0, len(m.altTextRows())-m.altTextVisibleRows())
}

func (m Model) viewAltText() string {
	post, ok := m.currentPost()
	if !ok || len(post.Media) == 0 {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			lipgloss.NewStyle().Foreground(muted).Render("this post has no images"))
	}
	w := m.altTextPanelWidth()
	name := post.AuthorName
	if name == "" {
		name = "someone"
	}
	rows := m.altTextRows()
	start := max(0, min(m.altTextMaxScroll(), m.altTextScroll))
	end := min(len(rows), start+m.altTextVisibleRows())
	visible := rows[start:end]

	footer := "A/enter/esc close"
	if len(rows) > m.altTextVisibleRows() {
		footer = fmt.Sprintf("↑/↓ scroll  ·  %d-%d/%d  ·  %s", start+1, end, len(rows), footer)
	}
	content := []string{
		lipgloss.NewStyle().Foreground(pink).Bold(true).Render("image descriptions"),
		lipgloss.NewStyle().Foreground(muted).Render(name + "  @" + post.Handle), "",
	}
	content = append(content, visible...)
	content = append(content, lipgloss.NewStyle().Foreground(muted).Render(footer))
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lavender).
		Padding(1, 2).Width(w).Render(lipgloss.JoinVertical(lipgloss.Left, content...))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func (m Model) helpKeysText() string {
	keys := "\n\nmove\n  ↑/k ↓/j      previous / next\n  ctrl+d/u     jump five\n  g / G        top / bottom\n  enter        open replies\nread\n  e / space    read full post\n  i            zoom image\n  A            image alt text\n  o            open in browser\n  y            copy link\n  C            copy post text\n  right-click  context menu\nactions\n  r            reply\n  l            like / unlike\n  R            refresh\n  P            new post\nfeed\n  f / b        for you ↔ following / bookmarks\n  /            search\n  L            lists\n  @            next account\n  X            columns layout\nsettings\n  M            mouse on / off\n  N            image mode native / ansi\n  ctrl+l       redraw screen\n  q            quit"
	if m.mode == modeThread {
		keys = "\n\nmove\n  ↑/k ↓/j      previous / next\n  ctrl+d/u     jump five\n  g / G        top / bottom\n  esc          back to timeline\nread\n  e / space    read full post\n  i            zoom image\n  A            image alt text\n  o            open in browser\n  y            copy link\n  C            copy post text\n  right-click  context menu\nactions\n  r            reply to selected\n  l            like / unlike\n  R            refresh replies\n  p            open parent thread\nfeed\n  /            search\nsettings\n  M            mouse on / off\n  N            image mode native / ansi\n  ctrl+l       redraw screen\n  q            quit"
	}
	if m.height < 25 {
		keys = "\n\nj/k move · g/G ends · f feed\nl like · r reply · y copy\nenter replies · e read · i zoom · A alt text\nR refresh · o browser\nP new · / search · @ account\nL lists · b saved · q quit"
		if m.mode == modeThread {
			keys = "\n\nj/k move · g/G ends\nl like · r reply · y copy\ne read · i zoom · A alt text\nR refresh · o browser · / search\nesc back · q quit"
		}
	}
	return keys
}

func (m Model) helpImagesText() string {
	images := "images: " + string(m.imageMode)
	if m.height >= 25 {
		// The reason for a downgraded renderer is long; the compact layout
		// only has room for the mode itself.
		if m.imageNote != "" {
			images += "\n" + m.imageNote
		}
		images += " · N toggles native/ansi"
	} else {
		images += " · N"
	}
	return images
}

// helpKeyLines is the full help's title and key list; it scrolls when the
// terminal is too short for all of it.
func (m Model) helpKeyLines() []string {
	title := lipgloss.NewStyle().Foreground(pink).Bold(true).Render("timeline keys")
	lines := []string{title}
	return append(lines, strings.Split(strings.TrimLeft(m.helpKeysText(), "\n"), "\n")...)
}

// helpPinnedLines is the always-visible bottom of the help: the image
// renderer state (and the reason for any downgrade) plus the close hint.
func (m Model) helpPinnedLines(w int) []string {
	imageBlock := lipgloss.NewStyle().Foreground(muted).Width(max(20, w-12)).Render(m.helpImagesText())
	out := []string{""}
	out = append(out, strings.Split(imageBlock, "\n")...)
	return append(out, "", lipgloss.NewStyle().Foreground(muted).Render("? or esc close"))
}

func (m Model) helpVisibleRows() int {
	w := min(54, columnContentWidth(m.width, 1))
	return max(4, m.height-4-len(m.helpPinnedLines(w))-2)
}

func (m Model) helpMaxScroll() int {
	return max(0, len(m.helpKeyLines())-m.helpVisibleRows())
}

func (m Model) viewHelp() string {
	w := columnContentWidth(m.width, 1)
	if w > 54 {
		w = 54
	}
	if m.height < 25 {
		// The compact layout is pinned by the PTY geometry tests; keep it
		// exactly as it renders, overflow and all.
		body := lipgloss.NewStyle().Foreground(pink).Bold(true).Render("timeline keys") + m.helpKeysText() +
			"\n\n" + lipgloss.NewStyle().Foreground(muted).Width(max(20, w-12)).Render(m.helpImagesText()) +
			"\n\n" + lipgloss.NewStyle().Foreground(muted).Render("? or esc close")
		box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lavender).
			Padding(1, 2).Width(w - 6).Render(body)
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
	}
	// Full help: the keys scroll inside the frame when the terminal is
	// shorter than the list; the image-mode footer stays pinned.
	keys := m.helpKeyLines()
	visible := m.helpVisibleRows()
	pinned := m.helpPinnedLines(w)
	scrolled := len(keys) > visible
	if scrolled {
		start := max(0, min(m.helpScroll, len(keys)-visible))
		end := min(len(keys), start+visible)
		keys = keys[start:end]
		pinned = append(pinned, lipgloss.NewStyle().Foreground(muted).
			Render(fmt.Sprintf("%d-%d/%d · j/k scroll", start+1, end, len(m.helpKeyLines()))))
	}
	body := strings.Join(append(keys, pinned...), "\n")
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lavender).
		Padding(1, 2).Width(w - 6).Render(body)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func truncateRunes(value string, maxLen int) string {
	runes := []rune(value)
	if len(runes) <= maxLen {
		return value
	}
	if maxLen <= 1 {
		return "…"
	}
	return string(runes[:maxLen-1]) + "…"
}
