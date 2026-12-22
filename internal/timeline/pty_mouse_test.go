//go:build darwin || linux

package timeline

import (
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/melqtx/xeet/pkg/api"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/creack/pty"
)

// mouseModel is the helper with mouse tracking enabled, matching production
// Run's tea.WithMouseCellMotion.
type mouseModel struct{ Model }

func (m mouseModel) Init() tea.Cmd { return nil }

func (m mouseModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.Model.Update(msg)
	return mouseModel{Model: next.(Model)}, cmd
}

func (m mouseModel) View() string { return m.Model.View() }

func TestTimelinePTYSgMouseHelper(t *testing.T) {
	if os.Getenv("XEET_PTY_MOUSE_HELPER") != "1" {
		return
	}
	m := New()
	m.configureColumns(repeatedColumnSpecs(1, FeedForYou, "", ""))
	m.columns[0].loading = false
	m.columns[0].posts = []api.TimelinePost{
		{ID: "1", AuthorName: "Alice", Handle: "alice", Text: "first post"},
		{ID: "2", AuthorName: "Bob", Handle: "bob", Text: "second post"},
		{ID: "3", AuthorName: "Carol", Handle: "carol", Text: "third post"},
	}
	m.resize()
	if _, err := tea.NewProgram(mouseModel{Model: m}, tea.WithAltScreen(),
		tea.WithMouseCellMotion(), tea.WithInput(os.Stdin), tea.WithOutput(os.Stdout)).Run(); err != nil {
		t.Fatal(err)
	}
}

func TestTimelinePTYSgrMouseClickSelects(t *testing.T) {
	if testing.Short() {
		t.Skip("pty")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTimelinePTYSgMouseHelper$")
	cmd.Env = append(os.Environ(), "XEET_PTY_MOUSE_HELPER=1", "TERM=xterm-256color", "NO_COLOR=1")
	terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()

	var captured synchronizedBuffer
	var mu sync.Mutex
	go func() {
		p := make([]byte, 65536)
		for {
			n, err := terminal.Read(p)
			mu.Lock()
			captured.Write(p[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()

	writeKey := func(key string) {
		t.Helper()
		if _, err := terminal.WriteString(key); err != nil {
			t.Fatal(err)
		}
		time.Sleep(150 * time.Millisecond)
	}

	time.Sleep(150 * time.Millisecond)
	// Startup probes: background color and cursor position replies.
	writeKey("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")

	// The viewport content starts on screen row 4 (0-based row 3); the second
	// post sits a couple of post blocks lower. Click its header line via SGR:
	// ESC [ < button ; col ; row M with 1-based col/row, button 0 = left.
	writeKey("\x1b[<0;10;9M")
	writeKey("\x1b[<0;10;9m") // release
	time.Sleep(150 * time.Millisecond)
	writeKey("q\n")

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("PTY helper failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("PTY helper did not exit; output:\n%s", capturedString(&mu, &captured))
	}

	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	output := captured.buf.String()
	mu.Unlock()
	// A click moved the selection off the first post: the frame shows the
	// selection bar on Bob or the counter advanced past 1/3.
	if !strings.Contains(output, "2/3") && !strings.Contains(output, "3/3") {
		t.Fatalf("mouse click did not move the selection; output:\n%s", output)
	}
}

func TestTimelinePTYSgrRightClickOpensContextMenu(t *testing.T) {
	if testing.Short() {
		t.Skip("pty")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTimelinePTYSgMouseHelper$")
	cmd.Env = append(os.Environ(), "XEET_PTY_MOUSE_HELPER=1", "TERM=xterm-256color", "NO_COLOR=1")
	terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()

	var captured synchronizedBuffer
	var mu sync.Mutex
	go func() {
		p := make([]byte, 65536)
		for {
			n, err := terminal.Read(p)
			mu.Lock()
			captured.Write(p[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()

	writeKey := func(key string) {
		t.Helper()
		if _, err := terminal.WriteString(key); err != nil {
			t.Fatal(err)
		}
		time.Sleep(150 * time.Millisecond)
	}

	time.Sleep(150 * time.Millisecond)
	writeKey("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R")

	// Button 2 = right: open the context menu on the first post, close it
	// with esc, then quit.
	writeKey("\x1b[<2;10;8M")
	writeKey("\x1b[<2;10;8m")
	time.Sleep(200 * time.Millisecond)
	writeKey("q\n")

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("PTY helper failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("PTY helper did not exit; output:\n%s", capturedString(&mu, &captured))
	}

	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	output := captured.buf.String()
	mu.Unlock()
	for _, want := range []string{"open replies", "copy link", "read full post"} {
		if !strings.Contains(output, want) {
			t.Fatalf("context menu missing %q; output:\n%s", want, output)
		}
	}
}

func capturedString(mu *sync.Mutex, b *synchronizedBuffer) string {
	mu.Lock()
	defer mu.Unlock()
	return b.buf.String()
}
