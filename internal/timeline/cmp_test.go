package timeline

import (
	"strings"
	"testing"
)

func TestHelpFrameDump(t *testing.T) {
	m := New()
	m.width, m.height = 80, 24
	m.resize()
	m.help = true
	view := m.View()
	for i, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "timeline keys") {
			t.Logf("title at line %d", i)
		}
	}
	t.Logf("lines=%d", len(strings.Split(view, "\n")))
}
