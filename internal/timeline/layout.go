package timeline

// columnLayout mirrors the frame geometry the view functions produce, so mouse
// hit-testing can map screen coordinates without parsing rendered text. The
// math must stay identical to shell/viewColumns; the layout test renders a
// frame and pins the numbers so the two cannot drift apart.
type columnLayout struct {
	left   int // left margin before the content block
	width  int // per-column content width
	gutter int // blank columns between rendered blocks
	top    int // screen row where the viewport content starts
	height int // viewport height in rows
	first  int // index of the first visible column
	count  int // number of visible columns
}

func (m Model) layout() columnLayout {
	height := max(1, m.height-4)
	if m.mode == modeThread || len(m.columns) <= 1 {
		// shell() renders one centered pane: a two-line header, a blank row,
		// then the viewport. Thread mode always uses the single-pane width.
		width := m.contentWidth()
		if m.mode == modeThread {
			width = columnContentWidth(m.width, 1)
		}
		return columnLayout{
			left: max(0, (m.width-width)/2), width: width, gutter: 0,
			top: 3, height: height, first: m.focus, count: 1,
		}
	}
	// viewColumns() renders a two-line header, then each block as a one-line
	// column header plus its viewport, so content starts one row earlier than
	// shell() but the extra header line makes up the difference.
	first, count := m.visibleColumnRange()
	width := columnContentWidth(m.width, count)
	totalWidth := width*count + columnGutter*(count-1)
	return columnLayout{
		left: max(0, (m.width-totalWidth)/2), width: width, gutter: columnGutter,
		top: 3, height: height, first: first, count: count,
	}
}

// columnAt maps a screen column to a visible column index, or -1.
func (l columnLayout) columnAt(x int) int {
	for i := 0; i < l.count; i++ {
		start := l.left + i*(l.width+l.gutter)
		if x >= start && x < start+l.width {
			return i
		}
	}
	return -1
}

// postAtLine finds the post occupying a content line, or -1. The blank
// separator line between two posts belongs to the post above it, so clicks
// and wheel events on the gap still land somewhere.
func postAtLine(starts []int, line int) int {
	target := -1
	for i := range starts {
		if starts[i] <= line {
			target = i
			continue
		}
		break
	}
	return target
}
