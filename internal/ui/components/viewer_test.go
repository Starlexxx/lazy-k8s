package components

import (
	"strings"
	"testing"
)

const (
	testTerminalWidth   = 80
	testTerminalHeight  = 24
	testWideWidth       = 100
	testCompactWidth    = 50
	testNarrowWidth     = 20
	testTinyWidth       = 15
	testTallHeight      = 40
	testScrollHeight    = 20
	testCompactHeight   = 10
	testShortHeight     = 5
	testScrollableLines = 100
)

func TestViewerLayoutFitsNarrowTerminals(t *testing.T) {
	styles := createTestStyles()
	yaml := NewYamlViewer(styles)
	yaml.SetContent("apiVersion: v1")

	diff := NewDiffViewer(styles)
	diff.SetContent("diff", "old", "new")

	logs := NewLogViewer(styles)
	logs.lines = []string{"log entry"}
	store := NewHistoryStore()
	store.Add(OperationRecord{Resource: "example"})
	history := NewHistoryViewer(styles, store)

	for name, render := range map[string]func(int, int) string{
		"yaml":    yaml.View,
		"diff":    diff.View,
		"logs":    logs.View,
		"history": history.View,
	} {
		t.Run(name, func(t *testing.T) {
			for width := range styles.Modal.GetHorizontalFrameSize() + 1 {
				if view := render(width, testShortHeight); view == "" {
					t.Errorf("empty view at width %d", width)
				}
			}
		})
	}
}

func TestViewerMultiDigitCounts(t *testing.T) {
	const matches = 12

	styles := createTestStyles()
	lines := make([]string, matches)
	indices := make([]int, matches)

	for i := range lines {
		lines[i] = "match"
		indices[i] = i
	}

	yaml := NewYamlViewer(styles)
	yaml.SetContent(strings.Join(lines, "\n"))
	yaml.searchQuery = "match"
	yaml.matchLines = indices
	yaml.matchIndex = matches - 1

	logs := NewLogViewer(styles)
	logs.lines = lines
	logs.searchQuery = "match"
	logs.matchLines = indices
	logs.matchIndex = matches - 1

	logView := logs.View(testTerminalWidth, testTerminalHeight)
	if !strings.Contains(logView, "Lines: 12") {
		t.Errorf("missing full line count:\n%s", logView)
	}

	for _, view := range []string{logView, yaml.View(testTerminalWidth, testTerminalHeight)} {
		if !strings.Contains(view, "12/12 matches") {
			t.Errorf("missing full match count:\n%s", view)
		}
	}
}
