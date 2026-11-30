//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestEnqueueTaskDedupesRedelivery proves server-side lost-response recovery
// (re-carried unacked tasks) never double-executes: the second delivery of an
// accepted task ID is acked again but not queued.
func TestEnqueueTaskDedupesRedelivery(t *testing.T) {
	pendingMu.Lock()
	seenTaskIDs = make(map[uint]struct{})
	seenTaskIDOrder = nil
	pendingTaskAcks = nil
	activeTaskIDs = make(map[uint]struct{})
	pendingMu.Unlock()
	abortMu.Lock()
	abortedTasks = make(map[uint]bool)
	abortMu.Unlock()
	drainTaskQueue()
	defer func() {
		pendingMu.Lock()
		seenTaskIDs = make(map[uint]struct{})
		seenTaskIDOrder = nil
		pendingTaskAcks = nil
		activeTaskIDs = make(map[uint]struct{})
		pendingMu.Unlock()
		abortMu.Lock()
		abortedTasks = make(map[uint]bool)
		abortMu.Unlock()
		drainTaskQueue()
	}()

	enqueueTask(Task{ID: 90001, Type: "shell", Command: "whoami"})
	enqueueTask(Task{ID: 90001, Type: "shell", Command: "whoami"})
	enqueueTask(Task{ID: 90002, Type: "shell", Command: "hostname"})

	queued := make(map[uint]int)
drain:
	for {
		select {
		case task := <-taskQueue:
			queued[task.ID]++
		default:
			break drain
		}
	}
	if queued[90001] != 1 {
		t.Fatalf("task 90001 queued %d times, want exactly 1", queued[90001])
	}
	if queued[90002] != 1 {
		t.Fatalf("task 90002 queued %d times, want exactly 1", queued[90002])
	}

	pendingMu.Lock()
	acks90001 := 0
	for _, id := range pendingTaskAcks {
		if id == 90001 {
			acks90001++
		}
	}
	pendingMu.Unlock()
	if acks90001 != 2 {
		t.Fatalf("task 90001 acked %d times, want 2 (accept + redelivery)", acks90001)
	}
}

func isolatePendingResults(t *testing.T) {
	t.Helper()
	pendingMu.Lock()
	oldResults, oldInflight, oldAcks := pendingResults, inflightResults, pendingTaskAcks
	pendingResults, inflightResults, pendingTaskAcks = nil, nil, nil
	pendingMu.Unlock()
	oldDropped := droppedResults.Load()
	oldPath := pendingResultsSpoolPath
	droppedResults.Store(0)
	pendingResultsSpoolPath = func() string { return filepath.Join(t.TempDir(), "results.spool") }
	t.Cleanup(func() {
		pendingMu.Lock()
		pendingResults, inflightResults, pendingTaskAcks = oldResults, oldInflight, oldAcks
		pendingMu.Unlock()
		droppedResults.Store(oldDropped)
		pendingResultsSpoolPath = oldPath
		select {
		case <-spoolDirty:
		default:
		}
	})
}

func TestEnqueueResultEnforcesAggregateByteBound(t *testing.T) {
	isolatePendingResults(t)
	chunk := strings.Repeat("x", maxPendingResultBytes/3+1)
	for i := 0; i < 3; i++ {
		enqueueResult(TaskResult{TaskID: uint(i + 1), Type: "shell", Output: chunk})
	}
	pendingMu.Lock()
	total := 0
	for _, result := range pendingResults {
		total += len(result.Output)
	}
	count := len(pendingResults)
	pendingMu.Unlock()
	if total > maxPendingResultBytes {
		t.Fatalf("pending output = %d bytes, limit %d", total, maxPendingResultBytes)
	}
	if count != 2 || droppedResults.Load() != 1 {
		t.Fatalf("queue count=%d dropped=%d, want count=2 dropped=1", count, droppedResults.Load())
	}
}

func TestOversizedTaskResultBecomesTerminalFailure(t *testing.T) {
	isolatePendingResults(t)
	enqueueResult(TaskResult{
		TaskID: 42, Type: "shell", Output: strings.Repeat("x", maxPendingResultBytes+1), Partial: true,
	})
	pendingMu.Lock()
	defer pendingMu.Unlock()
	if len(pendingResults) != 1 {
		t.Fatalf("pending results = %d, want terminal failure", len(pendingResults))
	}
	got := pendingResults[0]
	if got.TaskID != 42 || got.Output != "" || got.Error == "" || got.Partial || !got.Final || got.ResultID == "" {
		t.Fatalf("oversized result was not converted to a terminal failure: %+v", got)
	}
	if droppedResults.Load() != 1 {
		t.Fatalf("dropped count = %d, want 1", droppedResults.Load())
	}
}

func TestCancelTaskExecutionDoesNotLeakInactiveAbortMarkers(t *testing.T) {
	isolatePendingResults(t)
	drainTaskQueue()
	pendingMu.Lock()
	seenTaskIDs = make(map[uint]struct{})
	seenTaskIDOrder = nil
	activeTaskIDs = make(map[uint]struct{})
	pendingMu.Unlock()
	abortMu.Lock()
	abortedTasks = make(map[uint]bool)
	abortMu.Unlock()
	t.Cleanup(func() {
		drainTaskQueue()
		completeTask(991)
	})

	if cancelTaskExecution(999) {
		t.Fatal("inactive task reported a running execution")
	}
	abortMu.Lock()
	_, marked := abortedTasks[999]
	abortMu.Unlock()
	if marked {
		t.Fatal("inactive task left an abort marker")
	}

	enqueueTask(Task{ID: 991, Type: "shell", Command: "sleep 1"})
	if cancelTaskExecution(991) {
		t.Fatal("queued task reported a running execution")
	}
	abortMu.Lock()
	marked = abortedTasks[991]
	abortMu.Unlock()
	if !marked {
		t.Fatal("queued task was not marked aborted")
	}
	task := <-taskQueue
	result := runTask(task)
	completeTask(task.ID)
	if result.Error == "" {
		t.Fatal("aborted queued task did not produce a terminal error")
	}
	pendingMu.Lock()
	_, active := activeTaskIDs[991]
	pendingMu.Unlock()
	abortMu.Lock()
	marked = abortedTasks[991]
	abortMu.Unlock()
	if active || marked {
		t.Fatalf("completed task leaked lifecycle state: active=%v aborted=%v", active, marked)
	}
}
