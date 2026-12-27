package tui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestAttachmentNameFitsTerminalCells(t *testing.T) {
	for _, name := range []string{"夜の写真.jpg", "e\u0301cho.jpg", "ab\ncd", "👩‍💻.jpg"} {
		for width := 0; width < 12; width++ {
			got := truncateRunes(name, width)
			if lipgloss.Width(got) > width || lipgloss.Height(got) > 1 {
				t.Fatalf("width %d: %q", width, got)
			}
		}
	}
	if got := truncateRunes("写真.jpg", 3); got != "写…" {
		t.Fatalf("got %q", got)
	}
}
