package components

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/Starlexxx/lazy-k8s/internal/config"
	"github.com/Starlexxx/lazy-k8s/internal/k8s"
)

func TestNewLogViewer(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	if viewer == nil {
		t.Fatal("NewLogViewer returned nil")
	}

	if !viewer.follow {
		t.Error("New viewer should have follow enabled")
	}

	const expectedLogBufferLimit = 10_000

	if viewer.maxLines != expectedLogBufferLimit {
		t.Errorf("maxLines = %d, want %d", viewer.maxLines, expectedLogBufferLimit)
	}
}

func TestLogViewerStop(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.Stop()

	if viewer.cancel != nil {
		t.Error("cancel should be nil after Stop()")
	}
}

func TestLogViewerView(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.pod = "test-pod"
	viewer.lines = []string{"log line 1", "log line 2"}

	view := viewer.View(testTerminalWidth, testTerminalHeight)

	if view == "" {
		t.Error("View should not be empty")
	}

	if !strings.Contains(view, "Logs:") {
		t.Error("View should contain 'Logs:' title")
	}
}

func TestLogViewerViewWithFollow(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.pod = "test-pod"
	viewer.follow = true

	view := viewer.View(testTerminalWidth, testTerminalHeight)

	if !strings.Contains(view, "FOLLOW") {
		t.Error("View should contain FOLLOW indicator when following")
	}
}

func TestLogViewerScrollDown(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	lines := make([]string, testScrollableLines)
	for i := range lines {
		lines[i] = "log line"
	}

	viewer.lines = lines
	viewer.height = testScrollHeight

	msg := tea.KeyMsg{Type: tea.KeyDown}
	viewer, _ = viewer.Update(msg)

	if viewer.offset != 1 {
		t.Errorf("offset = %d, want 1", viewer.offset)
	}
}

func TestLogViewerScrollUp(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = []string{"line1", "line2", "line3"}
	viewer.offset = 2

	msg := tea.KeyMsg{Type: tea.KeyUp}
	viewer, _ = viewer.Update(msg)

	if viewer.offset != 1 {
		t.Errorf("offset = %d, want 1", viewer.offset)
	}

	if viewer.follow {
		t.Error("follow should be disabled after scrolling up")
	}
}

func TestLogViewerScrollUpAtTop(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = []string{"line1", "line2"}
	viewer.offset = 0

	msg := tea.KeyMsg{Type: tea.KeyUp}
	viewer, _ = viewer.Update(msg)

	if viewer.offset != 0 {
		t.Errorf("offset = %d, want 0", viewer.offset)
	}
}

func TestLogViewerToggleFollow(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.follow = true

	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}
	viewer, _ = viewer.Update(msg)

	if viewer.follow {
		t.Error("follow should be toggled off")
	}

	viewer, _ = viewer.Update(msg)

	if !viewer.follow {
		t.Error("follow should be toggled on")
	}
}

func TestLogViewerJumpToTop(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = make([]string, testScrollableLines)
	viewer.offset = 50

	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}}
	viewer, _ = viewer.Update(msg)

	if viewer.offset != 0 {
		t.Errorf("offset = %d, want 0", viewer.offset)
	}

	if viewer.follow {
		t.Error("follow should be disabled after jumping to top")
	}
}

func TestLogViewerJumpToBottom(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = make([]string, testScrollableLines)
	viewer.height = testScrollHeight

	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}}
	viewer, _ = viewer.Update(msg)

	if viewer.offset == 0 {
		t.Error("offset should not be 0 after jumping to bottom")
	}

	if !viewer.follow {
		t.Error("follow should be enabled after jumping to bottom")
	}
}

func TestLogViewerSearchActivation(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = []string{"line1", "line2"}

	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}}
	viewer, _ = viewer.Update(msg)

	if !viewer.searchActive {
		t.Error("Search should be active after pressing /")
	}
}

func TestLogViewerSearchEscape(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.searchActive = true

	msg := tea.KeyMsg{Type: tea.KeyEsc}
	viewer, _ = viewer.Update(msg)

	if viewer.searchActive {
		t.Error("Search should be inactive after pressing Escape")
	}
}

func TestLogViewerSearchEnter(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = []string{"error occurred", "info message", "error again"}
	viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("error")})

	msg := tea.KeyMsg{Type: tea.KeyEnter}
	viewer, _ = viewer.Update(msg)

	if viewer.searchActive {
		t.Error("Search should be inactive after pressing Enter")
	}

	if len(viewer.matchLines) != 2 {
		t.Errorf("matchLines = %d, want 2", len(viewer.matchLines))
	}

	if viewer.follow {
		t.Error("follow should be disabled after search")
	}
}

func TestLogViewerSearchNextMatch(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = []string{"error", "info", "error"}
	viewer.searchQuery = "error"
	viewer.performSearch()
	viewer.matchIndex = 0

	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}}
	viewer, _ = viewer.Update(msg)

	if viewer.matchIndex != 1 {
		t.Errorf("matchIndex = %d, want 1", viewer.matchIndex)
	}
}

func TestLogViewerSearchPrevMatch(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = []string{"error", "info", "error"}
	viewer.searchQuery = "error"
	viewer.performSearch()
	viewer.matchIndex = 1

	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'N'}}
	viewer, _ = viewer.Update(msg)

	if viewer.matchIndex != 0 {
		t.Errorf("matchIndex = %d, want 0", viewer.matchIndex)
	}
}

func TestLogViewerSearchPrevMatchWrap(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = []string{"error", "info", "error"}
	viewer.searchQuery = "error"
	viewer.performSearch()
	viewer.matchIndex = 0

	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'N'}}
	viewer, _ = viewer.Update(msg)

	if viewer.matchIndex != 1 {
		t.Errorf("matchIndex = %d, want 1 (wrapped)", viewer.matchIndex)
	}
}

func TestLogViewerPerformSearchEmpty(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = []string{"line1", "line2"}
	viewer.searchQuery = ""
	viewer.performSearch()

	if len(viewer.matchLines) != 0 {
		t.Error("Empty query should not match anything")
	}
}

func TestLogViewerPerformSearchCaseInsensitive(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = []string{"ERROR occurred", "info message"}
	viewer.searchQuery = "error"
	viewer.performSearch()

	if len(viewer.matchLines) != 1 {
		t.Errorf("matchLines = %d, want 1 (case insensitive)", len(viewer.matchLines))
	}
}

func TestLogViewerIsCurrentMatch(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.matchLines = []int{0, 2, 5}
	viewer.matchIndex = 1

	if !viewer.isCurrentMatch(2) {
		t.Error("Line 2 should be current match")
	}

	if viewer.isCurrentMatch(0) {
		t.Error("Line 0 should not be current match")
	}
}

func TestLogViewerIsCurrentMatchEmpty(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.matchLines = []int{}

	if viewer.isCurrentMatch(0) {
		t.Error("Should return false for empty matchLines")
	}
}

func TestLogViewerHighlightLogLine(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	tests := []struct {
		name string
		line string
	}{
		{"error line", "2024-01-15T10:30:00 ERROR something failed"},
		{"fatal line", "fatal: connection refused"},
		{"panic line", "panic: runtime error"},
		{"warn line", "WARN: disk space low"},
		{"info line", "info: server started"},
		{"timestamp line", "2024-01-15T10:30:00Z info message here"},
		{"plain line", "just a regular log line"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := viewer.highlightLogLine(tt.line)
			if result == "" {
				t.Error("highlightLogLine should not return empty string")
			}
		})
	}
}

func TestLogViewerPageDown(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = make([]string, testScrollableLines)
	viewer.height = testScrollHeight

	msg := tea.KeyMsg{Type: tea.KeyCtrlD}
	viewer, _ = viewer.Update(msg)

	if viewer.offset == 0 {
		t.Error("offset should not be 0 after page down")
	}
}

func TestLogViewerPageUp(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.lines = make([]string, testScrollableLines)
	viewer.height = testScrollHeight
	viewer.offset = 30

	msg := tea.KeyMsg{Type: tea.KeyCtrlU}
	viewer, _ = viewer.Update(msg)

	if viewer.offset >= 30 {
		t.Errorf("offset = %d, should be less than 30 after page up", viewer.offset)
	}

	if viewer.follow {
		t.Error("follow should be disabled after page up")
	}
}

func TestLogViewerFinalBatch(t *testing.T) {
	viewer := NewLogViewer(createTestStyles())

	_, cmd := viewer.Update(LogBatchMsg{Lines: []string{"new log line", "another line"}})
	if cmd != nil {
		t.Fatal("a completed stream should not schedule another read")
	}

	view := viewer.View(testTerminalWidth, testTerminalHeight)
	if !strings.Contains(view, "Lines: 2") || !strings.Contains(view, "[EOF]") {
		t.Fatalf("missing final log lines or EOF:\n%s", view)
	}
}

func TestLogViewerReadError(t *testing.T) {
	viewer := NewLogViewer(createTestStyles())

	_, cmd := viewer.Update(LogBatchMsg{Error: &testError{}})
	if cmd != nil {
		t.Fatal("a failed stream should not schedule another read")
	}

	view := viewer.View(testTerminalWidth, testTerminalHeight)
	if !strings.Contains(view, "Error: test error") || !strings.Contains(view, "Lines: 0") {
		t.Fatalf("error should be visible outside the log buffer:\n%s", view)
	}
}

func streamingBatch(lines ...string) LogBatchMsg {
	return LogBatchMsg{Lines: lines, next: func() tea.Msg { return nil }}
}

func TestLogViewerSearchAcrossBatches(t *testing.T) {
	viewer := NewLogViewer(createTestStyles())
	lines := make([]string, logBufferLimit)
	lines[0], lines[testTerminalHeight] = "warn old", "warn kept"
	viewer.Update(streamingBatch(lines...))
	viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("warn")})
	viewer.Update(tea.KeyMsg{Type: tea.KeyEnter})

	checkMatch := func(label, line string) {
		t.Helper()

		view := viewer.View(testTerminalWidth, testTerminalHeight)
		_, marked, _ := strings.Cut(view, "►")
		selected, _, _ := strings.Cut(marked, "\n")

		if !strings.Contains(view, label) || !strings.Contains(selected, line) {
			t.Fatalf("expected %s on %q:\n%s", label, line, view)
		}
	}

	checkMatch("1/2 matches", "warn old")
	viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	checkMatch("2/2 matches", "warn kept")

	viewer.Update(streamingBatch("info", "WARN new"))
	checkMatch("1/2 matches", "warn kept")
	viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'N'}})
	checkMatch("2/2 matches", "WARN new")
	viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	checkMatch("1/2 matches", "warn kept")

	viewer.Update(streamingBatch(make([]string, testTerminalHeight)...))
	viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	checkMatch("1/1 matches", "WARN new")
}

func TestLogViewerPauseAndResumeAtBufferLimit(t *testing.T) {
	viewer := NewLogViewer(createTestStyles())
	lines := make([]string, logBufferLimit)
	lines[len(lines)-1] = "previous tail"
	viewer.Update(streamingBatch(lines...))
	viewer.View(testTerminalWidth, testTerminalHeight)

	toggle := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}
	viewer.Update(toggle)
	viewer.Update(streamingBatch("new tail"))

	view := viewer.View(testTerminalWidth, testTerminalHeight)
	if !strings.Contains(view, "[PAUSED]") || !strings.Contains(view, "previous tail") ||
		strings.Contains(view, "new tail") {
		t.Fatalf("paused viewport moved after eviction:\n%s", view)
	}

	viewer.Update(toggle)

	view = viewer.View(testTerminalWidth, testTerminalHeight)
	if !strings.Contains(view, "[FOLLOW]") || !strings.Contains(view, "new tail") ||
		!strings.Contains(view, "Lines: 10000") {
		t.Fatalf("expected newest line in bounded buffer:\n%s", view)
	}

	viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})

	view = viewer.View(testTerminalWidth, testCompactHeight)
	if !strings.Contains(view, "enter search") || !strings.Contains(view, "new tail") {
		t.Fatalf("search hid the newest line after resize:\n%s", view)
	}
}

func TestLogViewerTimestampPreservesMessage(t *testing.T) {
	viewer := NewLogViewer(createTestStyles())
	for _, line := range []string{
		"2024-01-15T10:30:00Z x",
		"2024-01-15T10:30:00.123Z message",
		"2024-01-15T10:30:00.123",
	} {
		viewer.lines = []string{line}

		view := viewer.View(testTerminalWidth, testTerminalHeight)
		if !strings.Contains(view, line) {
			t.Errorf("expected full timestamp and message %q, got:\n%s", line, view)
		}
	}
}

func TestLogViewerViewNarrowWidth(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.pod = "test"
	viewer.lines = []string{"line1", "line2"}

	view := viewer.View(testNarrowWidth, testCompactHeight)

	if view == "" {
		t.Error("View should not be empty with narrow width")
	}
}

func TestLogViewerViewSmallHeight(t *testing.T) {
	styles := createTestStyles()
	viewer := NewLogViewer(styles)

	viewer.pod = "test"
	viewer.lines = []string{"line1", "line2"}

	view := viewer.View(testTerminalWidth, testShortHeight)

	if view == "" {
		t.Error("View should not be empty with small height")
	}
}

type testError struct{}

func (e *testError) Error() string {
	return "test error"
}

func TestPodCountLabel(t *testing.T) {
	tests := []struct {
		n    int
		want string
	}{
		{1, "1 pod"},
		{0, "0 pods"},
		{3, "3 pods"},
		{42, "42 pods"},
	}

	for _, tt := range tests {
		if got := podCountLabel(tt.n); got != tt.want {
			t.Errorf("podCountLabel(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestLogViewerViewUsesMultiTitle(t *testing.T) {
	client := k8s.NewTestClient(fake.NewSimpleClientset(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "apps", Name: "web-1", Labels: map[string]string{"app": "web"},
		},
	}))

	viewer := NewLogViewer(createTestStyles())
	defer viewer.Stop()

	name := strings.Repeat("web", 20)
	defaults := config.DefaultsConfig{FollowLogs: true}
	open := viewer.StartMulti(client, "apps", "Deployment", name, "app=web", defaults)
	_, read := viewer.Update(open())

	for read != nil {
		_, read = viewer.Update(read())
	}

	view := viewer.View(testTerminalWidth, testTerminalHeight)
	for _, want := range []string{"Logs: Deployment/web", "0/1 pod", "[EOF]", "[web-1] fake logs", "Lines: 1"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q after stream ended:\n%s", want, view)
		}
	}

	late := viewer.StartMulti(client, "apps", "Deployment", name, "app=web", defaults)()
	empty := viewer.StartMulti(client, "apps", "Job", "import", "app=missing", defaults)

	for _, result := range []tea.Msg{late, empty()} {
		if _, cmd := viewer.Update(result); cmd != nil {
			t.Fatal("stale or empty pod list scheduled a read")
		}
	}

	view = viewer.View(testTerminalWidth, testTerminalHeight)
	if !strings.Contains(view, "Logs: Job/import") ||
		!strings.Contains(view, "No pods match selector: app=missing") ||
		strings.Contains(view, "web-1") || strings.Contains(view, "0/1 pod") {
		t.Fatalf("unexpected logs after switching workloads:\n%s", view)
	}
}
