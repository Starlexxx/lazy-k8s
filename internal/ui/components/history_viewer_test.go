package components

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestHistoryViewer_Navigation(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()

	store.Add(OperationRecord{
		Type: OpScaleDeployment, Resource: "a", Namespace: "ns",
	})
	store.Add(OperationRecord{
		Type: OpRestartDeployment, Resource: "b", Namespace: "ns",
	})
	store.Add(OperationRecord{
		Type: OpDeleteResource, Resource: "c", Namespace: "ns",
	})

	viewer := NewHistoryViewer(styles, store)

	// Starts at cursor 0 (newest item)
	rec, ok := viewer.SelectedRecord()
	if !ok {
		t.Fatal("expected selected record")
	}

	if rec.Resource != "c" {
		t.Errorf("expected resource c (newest), got %s", rec.Resource)
	}

	// Move down
	viewer, _ = viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})

	rec, _ = viewer.SelectedRecord()
	if rec.Resource != "b" {
		t.Errorf("expected resource b, got %s", rec.Resource)
	}

	// Move to bottom
	viewer, _ = viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})

	rec, _ = viewer.SelectedRecord()
	if rec.Resource != "a" {
		t.Errorf("expected resource a (oldest), got %s", rec.Resource)
	}

	// Move to top
	viewer, _ = viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})

	rec, _ = viewer.SelectedRecord()
	if rec.Resource != "c" {
		t.Errorf("expected resource c, got %s", rec.Resource)
	}
}

func TestHistoryViewer_UndoKeepsDisplayedRecordAfterAppend(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()

	id := store.Add(OperationRecord{
		Type:      OpScaleDeployment,
		Resource:  "nginx",
		Namespace: "default",
		Undoable:  true,
	})

	viewer := NewHistoryViewer(styles, store)
	viewer.View(testTerminalWidth, testTerminalHeight)
	store.Add(OperationRecord{Type: OpScaleDeployment, Resource: "redis", Undoable: true})

	_, request := viewer.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	if request == nil || request.RecordID != id {
		t.Fatalf("expected request for displayed record ID %d, got %+v", id, request)
	}
}

func TestHistoryViewer_UndoRetry(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()

	id := store.Add(OperationRecord{
		Type:      OpScaleDeployment,
		Context:   "staging",
		Namespace: "apps",
		Resource:  "nginx",
		Undoable:  true,
	})
	viewer := NewHistoryViewer(styles, store)
	undo := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}}

	store.BeginUndo(id)

	view := viewer.View(testTerminalWidth, testTerminalHeight)
	if !strings.Contains(view, "[undoing]") {
		t.Fatalf("missing pending status:\n%s", view)
	}

	if _, request := viewer.Update(undo); request != nil {
		t.Fatal("duplicate undo while pending")
	}

	store.FinishUndo(id, context.DeadlineExceeded)

	view = viewer.View(testTerminalWidth, testTerminalHeight)
	if !strings.Contains(view, "staging") ||
		!strings.Contains(view, context.DeadlineExceeded.Error()) {
		t.Fatalf("missing context or failure reason:\n%s", view)
	}

	if _, retry := viewer.Update(undo); retry == nil || retry.RecordID != id {
		t.Fatal("expected undo retry for the failed record")
	}

	store.BeginUndo(id)
	store.FinishUndo(id, nil)

	view = viewer.View(testTerminalWidth, testTerminalHeight)
	if !strings.Contains(view, "[undone]") ||
		strings.Contains(view, context.DeadlineExceeded.Error()) {
		t.Fatalf("incorrect status after successful retry:\n%s", view)
	}

	if _, request := viewer.Update(undo); request != nil {
		t.Error("expected nil request for already-undone record")
	}
}

func TestHistoryViewer_ViewEmpty(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()
	viewer := NewHistoryViewer(styles, store)

	output := viewer.View(testTerminalWidth, testTerminalHeight)

	if !strings.Contains(output, "Operations History") {
		t.Error("expected title in output")
	}

	if !strings.Contains(output, "No operations recorded") {
		t.Error("expected empty state message")
	}
}

func TestHistoryViewer_ViewWithRecords(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()

	store.Add(OperationRecord{
		Type:      OpScaleDeployment,
		Resource:  "nginx",
		Namespace: "default",
		Timestamp: time.Date(2026, 1, 1, 12, 30, 0, 0, time.UTC),
		Undoable:  true,
	})

	viewer := NewHistoryViewer(styles, store)
	output := viewer.View(testWideWidth, testTerminalHeight)

	if !strings.Contains(output, "12:30:00") {
		t.Error("expected timestamp in output")
	}

	if !strings.Contains(output, "Scale Deployment") {
		t.Error("expected operation label in output")
	}

	if !strings.Contains(output, "nginx") {
		t.Error("expected resource name in output")
	}

	if !strings.Contains(output, "[undo]") {
		t.Error("expected [undo] tag for undoable record")
	}
}

func TestHistoryViewer_Reset(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()

	for i := range 5 {
		store.Add(OperationRecord{
			Type:     OpDeleteResource,
			Resource: string(rune('a' + i)),
		})
	}

	viewer := NewHistoryViewer(styles, store)

	// Move cursor down
	viewer, _ = viewer.Update(
		tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}},
	)
	viewer, _ = viewer.Update(
		tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}},
	)

	viewer.Reset()

	if viewer.cursor != 0 {
		t.Errorf("expected cursor 0 after reset, got %d", viewer.cursor)
	}

	if viewer.offset != 0 {
		t.Errorf("expected offset 0 after reset, got %d", viewer.offset)
	}
}

func TestHistoryViewer_PageNavigation(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()

	// Add enough records to require scrolling
	for i := range testScrollHeight + 1 {
		store.Add(OperationRecord{
			Type:      OpDeleteResource,
			Resource:  strconv.Itoa(i),
			Namespace: "default",
			Timestamp: time.Now(),
		})
	}

	viewer := NewHistoryViewer(styles, store)

	// Must render once to set height so visibleHeight() works
	viewer.View(testWideWidth, testScrollHeight)

	// ctrl+d for page down (matching the handler in history_viewer.go)
	viewer, _ = viewer.Update(
		tea.KeyMsg{Type: tea.KeyCtrlD},
	)

	if viewer.cursor == 0 {
		t.Error("expected cursor to move after ctrl+d")
	}

	// ctrl+u for page up
	prevCursor := viewer.cursor

	viewer, _ = viewer.Update(
		tea.KeyMsg{Type: tea.KeyCtrlU},
	)

	if viewer.cursor >= prevCursor {
		t.Error("expected cursor to move up after ctrl+u")
	}
}

func TestHistoryViewer_ScrollbarRendered(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()

	// Add many records to trigger scrollbar
	for i := range testScrollHeight + 1 {
		store.Add(OperationRecord{
			Type:      OpDeleteResource,
			Resource:  strconv.Itoa(i),
			Namespace: "default",
			Timestamp: time.Now(),
		})
	}

	viewer := NewHistoryViewer(styles, store)
	output := viewer.View(testWideWidth, testScrollHeight)

	// Scrollbar uses "█" indicator
	if !strings.Contains(output, "█") {
		t.Error("expected scrollbar indicator in output")
	}
}

func TestHistoryViewer_NonUndoableNoCmd(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()

	store.Add(OperationRecord{
		Type:     OpDeleteResource,
		Resource: "pod",
		Undoable: false,
	})

	viewer := NewHistoryViewer(styles, store)
	_, request := viewer.Update(
		tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}},
	)

	if request != nil {
		t.Error("expected nil request for non-undoable record")
	}
}

func TestHistoryViewer_NonKeyMsgIgnored(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()
	viewer := NewHistoryViewer(styles, store)

	// Non-key message should be ignored
	_, request := viewer.Update("not a key msg")

	if request != nil {
		t.Error("expected nil request for non-key message")
	}
}

func TestHistoryViewer_SelectedRecordEmpty(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()
	viewer := NewHistoryViewer(styles, store)

	_, ok := viewer.SelectedRecord()
	if ok {
		t.Error("expected ok=false for empty store")
	}
}

func TestHistoryViewer_RenderNonUndoableRecord(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()

	store.Add(OperationRecord{
		Type:      OpRestartDeployment,
		Resource:  "nginx",
		Namespace: "default",
		Timestamp: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC),
		Undoable:  false,
	})

	viewer := NewHistoryViewer(styles, store)
	output := viewer.View(testWideWidth, testTerminalHeight)

	if !strings.Contains(output, "Restart Deployment") {
		t.Error("expected operation label in output")
	}

	// Non-undoable should not have [undo] tag
	if strings.Contains(output, "[undo]") {
		t.Error("non-undoable record should not show [undo] tag")
	}
}

func TestHistoryViewer_LineTruncation(t *testing.T) {
	t.Parallel()

	styles := createTestStyles()
	store := NewHistoryStore()

	store.Add(OperationRecord{
		Type:      OpScaleDeployment,
		Resource:  "very-long-deployment-name-that-exceeds-normal-width",
		Namespace: "extremely-long-namespace-name",
		Timestamp: time.Now(),
		Undoable:  true,
	})

	viewer := NewHistoryViewer(styles, store)

	// Render at narrow width to trigger truncation
	output := viewer.View(testCompactWidth, testTerminalHeight)
	if !strings.Contains(output, "...") {
		t.Error("expected truncated line with '...'")
	}
}
