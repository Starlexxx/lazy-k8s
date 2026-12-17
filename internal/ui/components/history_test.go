package components

import (
	"context"
	"testing"
	"time"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
)

func TestHistoryStore_AddAndGet(t *testing.T) {
	t.Parallel()

	store := NewHistoryStore()

	id := store.Add(OperationRecord{
		Type:      OpScaleDeployment,
		Resource:  "nginx",
		Namespace: "default",
		Message:   "Scaled nginx from 1 to 3 replicas",
		Undoable:  true,
		Replicas:  k8s.FieldChange[int32]{UID: "demo", Field: "replicas", Before: 1, After: 3},
	})

	if id != 0 {
		t.Errorf("expected first ID = 0, got %d", id)
	}

	if store.Len() != 1 {
		t.Errorf("expected Len() = 1, got %d", store.Len())
	}

	rec, ok := store.Get(id)
	if !ok {
		t.Fatal("expected Get to return true")
	}

	if rec.Resource != "nginx" {
		t.Errorf("expected Resource = nginx, got %s", rec.Resource)
	}

	if rec.Replicas.Before != 1 || rec.Replicas.After != 3 || rec.Replicas.UID != "demo" ||
		rec.Replicas.Field != "replicas" {
		t.Errorf("unexpected change: %+v", rec.Replicas)
	}
}

func TestHistoryStore_RecordsNewestFirst(t *testing.T) {
	t.Parallel()

	store := NewHistoryStore()

	store.Add(OperationRecord{
		Type:      OpScaleDeployment,
		Resource:  "first",
		Namespace: "default",
		Timestamp: time.Now().Add(-time.Minute),
	})

	store.Add(OperationRecord{
		Type:      OpRestartDeployment,
		Resource:  "second",
		Namespace: "default",
	})

	records := store.Records()
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}

	// Newest first
	if records[0].Resource != "second" {
		t.Errorf("expected first record = second, got %s", records[0].Resource)
	}

	if records[1].Resource != "first" {
		t.Errorf("expected second record = first, got %s", records[1].Resource)
	}
}

func TestHistoryStore_UndoRetry(t *testing.T) {
	t.Parallel()

	store := NewHistoryStore()

	id := store.Add(OperationRecord{
		Type:      OpSuspendCronJob,
		Resource:  "cleanup",
		Namespace: "default",
		Undoable:  true,
	})

	rec, ok := store.BeginUndo(id)
	if !ok || rec.ID != 0 || !rec.UndoPending || rec.Undone {
		t.Fatalf("expected the first record to be pending: %+v", rec)
	}

	if _, ok := store.BeginUndo(id); ok {
		t.Fatal("duplicate undo accepted while pending")
	}

	store.FinishUndo(id, context.DeadlineExceeded)

	rec, _ = store.Get(id)
	if rec.UndoPending || rec.Undone || rec.UndoError != context.DeadlineExceeded.Error() {
		t.Fatalf("unexpected state after failure: %+v", rec)
	}

	rec, ok = store.BeginUndo(id)
	if !ok || !rec.UndoPending || rec.UndoError != "" {
		t.Fatalf("retry should clear the previous error: %+v", rec)
	}

	store.FinishUndo(id, nil)

	rec, _ = store.Get(id)
	if rec.UndoPending || !rec.Undone || rec.UndoError != "" {
		t.Fatalf("unexpected state after success: %+v", rec)
	}

	if _, ok := store.BeginUndo(id); ok {
		t.Fatal("already undone record accepted")
	}
}

func TestHistoryStore_GetInvalidID(t *testing.T) {
	t.Parallel()

	store := NewHistoryStore()

	_, ok := store.Get(-1)
	if ok {
		t.Error("expected Get(-1) to return false")
	}

	_, ok = store.Get(999)
	if ok {
		t.Error("expected Get(999) to return false")
	}
}

func TestHistoryStore_TimestampAutoSet(t *testing.T) {
	t.Parallel()

	store := NewHistoryStore()

	before := time.Now()

	store.Add(OperationRecord{
		Type:      OpDeleteResource,
		Resource:  "pod/test",
		Namespace: "default",
	})

	after := time.Now()

	rec, _ := store.Get(0)
	if rec.Timestamp.Before(before) || rec.Timestamp.After(after) {
		t.Error("expected timestamp to be auto-set to current time")
	}
}

func TestOperationLabel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		op    OperationType
		label string
	}{
		{OpScaleDeployment, "Scale Deployment"},
		{OpRestartDaemonSet, "Restart DaemonSet"},
		{OpDeleteResource, "Delete"},
		{OpSuspendCronJob, "Suspend CronJob"},
		{OpResumeCronJob, "Resume CronJob"},
		{OpEditResource, "Edit Resource"},
		{OpTriggerCronJob, "Trigger CronJob"},
	}

	for _, tt := range tests {
		if got := operationLabel(tt.op); got != tt.label {
			t.Errorf(
				"operationLabel(%d) = %q, want %q",
				tt.op, got, tt.label,
			)
		}
	}
}

func TestOperationLabel_Unknown(t *testing.T) {
	t.Parallel()

	label := operationLabel(OperationType(999))
	if label != "Unknown(999)" {
		t.Errorf("expected Unknown(999), got %q", label)
	}
}
