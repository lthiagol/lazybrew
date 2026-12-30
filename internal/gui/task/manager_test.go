package task

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"lazybrew/internal/brew/brewtest"
)

func afterTask() (<-chan string, <-chan error, error) {
	errCh := make(chan error, 1)
	errCh <- nil
	return nil, errCh, nil
}

func TestManager_Sequential(t *testing.T) {
	m := NewManager(10)

	runCh := make(chan int, 2)

	t1 := &Task{
		ID:    "1",
		Title: "task1",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			runCh <- 1
			return afterTask()
		},
	}
	t2 := &Task{
		ID:    "2",
		Title: "task2",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			runCh <- 2
			return afterTask()
		},
	}

	_, err := m.Enqueue(t1)
	if err != nil {
		t.Fatal(err)
	}
	// Nothing is running yet (RunNext hasn't been called), so the second
	// enqueue also reports EnqueueStarted — both callers must RunNext.
	res, err := m.Enqueue(t2)
	if err != nil {
		t.Fatal(err)
	}
	if res != EnqueueStarted {
		t.Fatalf("expected EnqueueStarted while idle, got %v", res)
	}

	if m.IsRunning() {
		t.Fatal("expected manager to be idle before RunNext")
	}

	msg := m.RunNext()()
	if _, ok := msg.(TaskStartedMsg); !ok {
		t.Fatalf("expected TaskStartedMsg, got %T", msg)
	}

	if !m.IsRunning() {
		t.Fatal("expected manager to be running after start")
	}

	msg = m.RunNext()()
	completed, ok := msg.(TaskCompletedMsg)
	if !ok {
		t.Fatalf("expected TaskCompletedMsg, got %T", msg)
	}
	if completed.ID != "1" {
		t.Errorf("expected task 1 to complete first, got %s", completed.ID)
	}

	msg = m.RunNext()()
	if _, ok := msg.(TaskStartedMsg); !ok {
		t.Fatalf("expected TaskStartedMsg for task 2, got %T", msg)
	}

	msg = m.RunNext()()
	completed, ok = msg.(TaskCompletedMsg)
	if !ok {
		t.Fatalf("expected TaskCompletedMsg, got %T", msg)
	}
	if completed.ID != "2" {
		t.Errorf("expected task 2 to complete, got %s", completed.ID)
	}

	close(runCh)
	var order []int
	for v := range runCh {
		order = append(order, v)
	}
	if len(order) != 2 || order[0] != 1 || order[1] != 2 {
		t.Errorf("expected order [1 2], got %v", order)
	}

	if m.RunNext() != nil {
		t.Fatal("expected nil when queue empty")
	}
	if m.IsRunning() {
		t.Fatal("expected manager to be idle")
	}
}

func TestManager_QueueFull(t *testing.T) {
	m := NewManager(3)

	_, err := m.Enqueue(&Task{ID: "a", Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
		return afterTask()
	}})
	if err != nil {
		t.Fatal(err)
	}

	_, err = m.Enqueue(&Task{ID: "b", Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
		return afterTask()
	}})
	if err != nil {
		t.Fatal(err)
	}

	_, err = m.Enqueue(&Task{ID: "c", Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
		return afterTask()
	}})
	if err != nil {
		t.Fatal(err)
	}

	_, err = m.Enqueue(&Task{ID: "d", Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
		return nil, nil, nil
	}})
	if err != ErrQueueFull {
		t.Fatalf("expected ErrQueueFull, got %v", err)
	}

	if m.IsRunning() {
		t.Fatal("expected idle before RunNext")
	}
}

func TestManager_RunNextIdle(t *testing.T) {
	m := NewManager(10)
	if cmd := m.RunNext(); cmd != nil {
		t.Fatal("expected nil when no tasks queued")
	}
}

func TestManager_EnqueueAfterCompletion(t *testing.T) {
	m := NewManager(10)
	var ran atomic.Int32

	_, _ = m.Enqueue(&Task{
		ID: "t1",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			ran.Add(1)
			return afterTask()
		},
	})

	msg := m.RunNext()()
	if _, ok := msg.(TaskStartedMsg); !ok {
		t.Fatalf("expected TaskStartedMsg, got %T", msg)
	}

	msg = m.RunNext()()
	if _, ok := msg.(TaskCompletedMsg); !ok {
		t.Fatalf("expected TaskCompletedMsg, got %T", msg)
	}

	_, _ = m.Enqueue(&Task{
		ID: "t2",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			ran.Add(1)
			return afterTask()
		},
	})

	msg = m.RunNext()()
	if _, ok := msg.(TaskStartedMsg); !ok {
		t.Fatalf("expected TaskStartedMsg, got %T", msg)
	}

	msg = m.RunNext()()
	if _, ok := msg.(TaskCompletedMsg); !ok {
		t.Fatalf("expected TaskCompletedMsg, got %T", msg)
	}

	if n := ran.Load(); n != 2 {
		t.Errorf("expected both tasks to run, got %d", n)
	}
}

func TestManager_StreamingOutput(t *testing.T) {
	m := NewManager(10)
	expected := []string{"a", "b", "c"}

	task := &Task{
		ID:    "s1",
		Title: "Stream",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			out := make(chan string)
			errCh := make(chan error, 1)
			go func() {
				for _, s := range expected {
					out <- s
				}
				errCh <- nil
				close(out)
			}()
			return out, errCh, nil
		},
	}

	m.Enqueue(task)

	msg := m.RunNext()()
	if _, ok := msg.(TaskStartedMsg); !ok {
		t.Fatalf("expected TaskStartedMsg, got %T", msg)
	}

	var got []string
	for {
		msg := m.RunNext()()
		switch v := msg.(type) {
		case TaskOutputMsg:
			got = append(got, v.Lines...)
		case TaskCompletedMsg:
			if v.Err != nil {
				t.Errorf("expected a clean completion, got %v", v.Err)
			}
			goto done
		default:
			t.Fatalf("unexpected msg type %T", msg)
		}
	}
done:

	if len(got) != len(expected) {
		t.Fatalf("got %d lines, want %d: %v", len(got), len(expected), got)
	}
	for i, s := range expected {
		if got[i] != s {
			t.Errorf("line %d: got %q, want %q", i, got[i], s)
		}
	}

}

func TestManager_RunImmediateError(t *testing.T) {
	m := NewManager(10)

	task := &Task{
		ID: "fail",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			return nil, nil, brewtest.ErrTest
		},
	}

	m.Enqueue(task)
	// Run is called by the first reader, so the task starts and then fails.
	if _, ok := m.RunNext()().(TaskStartedMsg); !ok {
		t.Fatal("expected TaskStartedMsg")
	}
	msg := m.RunNext()()
	comp, ok := msg.(TaskCompletedMsg)
	if !ok {
		t.Fatalf("expected TaskCompletedMsg, got %T", msg)
	}
	if comp.Err != brewtest.ErrTest {
		t.Errorf("expected error, got %v", comp.Err)
	}
}

func TestManager_EnqueueStartsWhenIdle(t *testing.T) {
	m := NewManager(10)

	task := &Task{
		ID: "t1",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			return afterTask()
		},
	}

	res, err := m.Enqueue(task)
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if res != EnqueueStarted {
		t.Fatalf("expected EnqueueStarted when manager is idle, got %v", res)
	}
}

func TestManager_EnqueuePendingWhenRunning(t *testing.T) {
	m := NewManager(10)

	t1 := &Task{
		ID: "t1",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			return make(chan string), make(chan error, 1), nil
		},
	}

	m.Enqueue(t1)
	m.RunNext()()

	t2 := &Task{
		ID: "t2",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			return afterTask()
		},
	}

	res, err := m.Enqueue(t2)
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if res != EnqueueQueued {
		t.Fatalf("expected EnqueueQueued when a task is already running, got %v", res)
	}
}

func TestManager_CancelCurrent(t *testing.T) {
	m := NewManager(10)
	cancelled := make(chan struct{})
	started := make(chan struct{})

	task := &Task{
		ID: "cancelme",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			close(started)
			out := make(chan string)
			errCh := make(chan error, 1)
			go func() {
				<-ctx.Done()
				close(cancelled)
				errCh <- ctx.Err()
			}()
			return out, errCh, nil
		},
	}

	m.Enqueue(task)
	m.RunNext()()

	// The reader calls Run; Esc comes once Run has started, so the cancel
	// reaches the running task rather than ending it before Run.
	done := make(chan tea.Msg, 1)
	reader := m.RunNext()
	go func() { done <- reader() }()
	<-started
	m.CancelCurrent()

	<-cancelled

	msg := <-done
	comp, ok := msg.(TaskCompletedMsg)
	if !ok {
		t.Fatalf("expected TaskCompletedMsg, got %T", msg)
	}
	if comp.ID != "cancelme" {
		t.Errorf("completed ID = %q, want cancelme", comp.ID)
	}
	if comp.Err == nil {
		t.Fatal("expected non-nil error after cancel")
	}
}

// TestManager_DrainsOutputBeforeError locks r1 finding 15: when the error
// is already buffered while output lines are still pending, the lines must
// be delivered before the completion — not dropped.
func TestManager_DrainsOutputBeforeError(t *testing.T) {
	m := NewManager(10)
	lines := []string{"l1", "l2", "l3"}

	task := &Task{
		ID: "drain",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			// Everything is buffered up front, so both channels are
			// readable at once — the exact race the finding describes.
			out := make(chan string, len(lines))
			for _, l := range lines {
				out <- l
			}
			close(out)
			errCh := make(chan error, 1)
			errCh <- nil
			return out, errCh, nil
		},
	}

	m.Enqueue(task)
	msg := m.RunNext()()
	if _, ok := msg.(TaskStartedMsg); !ok {
		t.Fatalf("expected TaskStartedMsg, got %T", msg)
	}

	var got []string
	for {
		msg := m.RunNext()()
		switch v := msg.(type) {
		case TaskOutputMsg:
			got = append(got, v.Lines...)
			continue
		case TaskCompletedMsg:
			if len(got) != len(lines) {
				t.Fatalf("expected all %d lines before completion, got %d: %v", len(lines), len(got), got)
			}
			return
		default:
			t.Fatalf("unexpected msg %T", msg)
		}
	}
}

// TestManager_CancelledCompletion: a task cancelled through its context
// completes with context.Canceled as its error, so a cancel reads as a cancel,
// not a failure (r1 finding 23).
func TestManager_CancelledCompletion(t *testing.T) {
	m := NewManager(10)

	task := &Task{
		ID: "cancelstatus",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			out := make(chan string)
			errCh := make(chan error, 1)
			go func() {
				<-ctx.Done()
				errCh <- ctx.Err()
			}()
			return out, errCh, nil
		},
	}

	m.Enqueue(task)
	m.RunNext()()
	m.CancelCurrent()

	msg := m.RunNext()()
	comp, ok := msg.(TaskCompletedMsg)
	if !ok {
		t.Fatalf("expected TaskCompletedMsg, got %T", msg)
	}
	if !errors.Is(comp.Err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", comp.Err)
	}
}

// TestManager_ErrorDoesNotDropBufferedLines (C10): a task that writes its lines
// and then its error at once loses none of its lines, whichever case the
// reader's select takes first. Run 500 times under -race.
func TestManager_ErrorDoesNotDropBufferedLines(t *testing.T) {
	const lines = 20
	for iter := 0; iter < 500; iter++ {
		m := NewManager(10)
		m.Enqueue(&Task{
			ID:    "c10",
			Title: "c10",
			Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
				out := make(chan string, lines)
				errCh := make(chan error, 1)
				go func() {
					for i := 0; i < lines; i++ {
						out <- fmt.Sprint(i)
					}
					errCh <- brewtest.ErrTest
					close(out)
				}()
				return out, errCh, nil
			},
		})
		m.RunNext()()
		got := 0
		for done := false; !done; {
			switch v := m.RunNext()().(type) {
			case TaskOutputMsg:
				got += len(v.Lines)
			case TaskCompletedMsg:
				if got != lines {
					t.Fatalf("iteration %d: %d of %d lines arrived before the completion", iter, got, lines)
				}
				done = true
			default:
				t.Fatalf("unexpected msg %T", v)
			}
		}
	}
}

// TestManager_CancelEndsTheDrain (C10, cancel path): a task that never closes
// its output still completes once it is cancelled. The reader does not wait on
// output that will not come.
func TestManager_CancelEndsTheDrain(t *testing.T) {
	m := NewManager(10)
	m.Enqueue(&Task{
		ID:    "cancel",
		Title: "cancel",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			out := make(chan string)
			errCh := make(chan error, 1)
			go func() {
				<-ctx.Done()
				errCh <- ctx.Err()
			}()
			return out, errCh, nil
		},
	})
	m.RunNext()()
	done := make(chan tea.Msg)
	go func() { done <- m.RunNext()() }()
	m.CancelCurrent()
	select {
	case msg := <-done:
		c, ok := msg.(TaskCompletedMsg)
		if !ok || !errors.Is(c.Err, context.Canceled) {
			t.Fatalf("want a cancelled completion, got %#v", msg)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a cancelled task never completed: the reader waits on output that will not come")
	}
}

// TestManager_OutputArrivesInOrderInBatches: the lines of a long run come in
// order, in batches of at most taskOutputBatch.
func TestManager_OutputArrivesInOrderInBatches(t *testing.T) {
	const lines = 3*taskOutputBatch + 7
	m := NewManager(10)
	m.Enqueue(&Task{
		ID:    "batch",
		Title: "batch",
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			out := make(chan string, lines)
			for i := 0; i < lines; i++ {
				out <- fmt.Sprint(i)
			}
			close(out)
			errCh := make(chan error, 1)
			errCh <- nil
			return out, errCh, nil
		},
	})
	m.RunNext()()
	var got []string
	for done := false; !done; {
		switch v := m.RunNext()().(type) {
		case TaskOutputMsg:
			if len(v.Lines) > taskOutputBatch {
				t.Fatalf("a batch of %d lines, want at most %d", len(v.Lines), taskOutputBatch)
			}
			got = append(got, v.Lines...)
		case TaskCompletedMsg:
			done = true
		default:
			t.Fatalf("unexpected msg %T", v)
		}
	}
	if len(got) != lines {
		t.Fatalf("got %d lines, want %d", len(got), lines)
	}
	for i, line := range got {
		if line != fmt.Sprint(i) {
			t.Fatalf("line %d = %q, want %q", i, line, fmt.Sprint(i))
		}
	}
}

// Idle is true only when nothing runs and nothing waits in the queue.
func TestManager_Idle(t *testing.T) {
	m := NewManager(10)
	if !m.Idle() {
		t.Fatal("a new manager is idle")
	}
	_, _ = m.Enqueue(&Task{ID: "t1", Run: func(context.Context) (<-chan string, <-chan error, error) {
		return afterTask()
	}})
	if m.Idle() {
		t.Fatal("a queued task is not idle")
	}
	if _, ok := m.RunNext()().(TaskStartedMsg); !ok {
		t.Fatal("expected TaskStartedMsg")
	}
	if m.Idle() {
		t.Fatal("a running task is not idle")
	}
	if _, ok := m.RunNext()().(TaskCompletedMsg); !ok {
		t.Fatal("expected TaskCompletedMsg")
	}
	if m.Idle() {
		t.Fatal("a completion Update has not handled is not idle")
	}
	if m.RunNext() != nil {
		t.Fatal("nothing queued: RunNext has nothing to start")
	}
	if !m.Idle() {
		t.Fatal("a handled completion leaves the manager idle")
	}
}

// A Run that blocks never holds RunNext: starting a task only makes it
// current, the reader calls Run, and Esc cancels it while Run still blocks
// (FC1).
func TestManager_BlockingRunDoesNotBlockRunNext(t *testing.T) {
	m := NewManager(10)
	release := make(chan struct{})
	entered := make(chan struct{})
	m.Enqueue(&Task{ID: "slow", Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
		errCh := make(chan error, 1)
		errCh <- ctx.Err()
		return nil, errCh, nil
	}})

	started := make(chan tea.Cmd, 1)
	go func() { started <- m.RunNext() }()
	var cmd tea.Cmd
	select {
	case cmd = <-started:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("RunNext blocked on the task's Run")
	}
	if _, ok := cmd().(TaskStartedMsg); !ok {
		t.Fatal("expected TaskStartedMsg")
	}

	done := make(chan tea.Msg, 1)
	reader := m.RunNext()
	go func() { done <- reader() }()
	<-entered
	m.CancelCurrent()
	select {
	case msg := <-done:
		c, ok := msg.(TaskCompletedMsg)
		if !ok || !errors.Is(c.Err, context.Canceled) {
			t.Fatalf("want a cancelled completion, got %#v", msg)
		}
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("Esc did not cancel a Run that blocks")
	}
}

// While a reader is out, RunNext issues no second one.
func TestManager_OneReaderAtATime(t *testing.T) {
	m := NewManager(10)
	out := make(chan string)
	errCh := make(chan error, 1)
	m.Enqueue(&Task{ID: "a", Run: func(context.Context) (<-chan string, <-chan error, error) {
		return out, errCh, nil
	}})
	m.RunNext()()
	reader := m.RunNext()
	if reader == nil {
		t.Fatal("expected the first reader")
	}
	if m.RunNext() != nil {
		t.Fatal("a second reader was issued while the first is out")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- reader() }()
	out <- "line"
	if msg, ok := (<-done).(TaskOutputMsg); !ok || msg.Lines[0] != "line" {
		t.Fatalf("want the line, got %#v", msg)
	}
	if m.RunNext() == nil {
		t.Fatal("the reader returned: the next one is issued")
	}
}

// FC2: task A completes in its reader before Update handles the completion.
// In that window an Enqueue of B is queued, not started; the completion's
// RunNext starts B, and B's start issues its one reader. B completes once.
func TestManager_LateCompletionGivesOneReader(t *testing.T) {
	m := NewManager(10)
	var bRuns atomic.Int32
	m.Enqueue(&Task{ID: "A", Run: func(context.Context) (<-chan string, <-chan error, error) {
		return afterTask()
	}})
	m.RunNext()()
	if _, ok := m.RunNext()().(TaskCompletedMsg); !ok {
		t.Fatal("expected A's completion")
	}

	// The completion is in flight; the user confirms B.
	res, err := m.Enqueue(&Task{ID: "B", Run: func(context.Context) (<-chan string, <-chan error, error) {
		bRuns.Add(1)
		return afterTask()
	}})
	if err != nil || res != EnqueueQueued {
		t.Fatalf("B must queue behind A's unhandled completion, got %v %v", res, err)
	}

	// Update handles A's completion.
	started, ok := m.RunNext()().(TaskStartedMsg)
	if !ok || started.ID != "B" {
		t.Fatalf("want B started, got %#v", started)
	}
	// Update handles B's start: one reader. Any further RunNext while it is
	// out (a stale handler) gets none.
	reader := m.RunNext()
	if extra := m.RunNext(); extra != nil {
		t.Fatal("a second reader for B")
	}
	msgs := make(chan tea.Msg, 2)
	go func() { msgs <- reader() }()
	c, ok := (<-msgs).(TaskCompletedMsg)
	if !ok || c.ID != "B" {
		t.Fatalf("want B's completion, got %#v", c)
	}
	if m.RunNext() != nil {
		t.Fatal("B completes once")
	}
	if n := bRuns.Load(); n != 1 {
		t.Fatalf("B's Run called %d times, want 1", n)
	}
}

// holdUntilCancelled is a task whose Run returns at once and whose completion
// waits for its context. ran counts the Run calls.
func holdUntilCancelled(id string, ran *int32) *Task {
	return &Task{
		ID:    id,
		Title: "Task " + id,
		Run: func(ctx context.Context) (<-chan string, <-chan error, error) {
			if ran != nil {
				atomic.AddInt32(ran, 1)
			}
			errCh := make(chan error, 1)
			go func() {
				<-ctx.Done()
				errCh <- ctx.Err()
			}()
			return nil, errCh, nil
		},
	}
}

func unfinishedIDs(m *Manager) []string {
	var ids []string
	for _, t := range m.Unfinished() {
		ids = append(ids, t.ID)
	}
	return ids
}

// Unfinished lists the current task, then the queue; a finished task drops out.
func TestManager_UnfinishedListsCurrentThenQueued(t *testing.T) {
	m := NewManager(10)
	m.Enqueue(holdUntilCancelled("a", nil))
	m.Enqueue(holdUntilCancelled("b", nil))
	m.Enqueue(holdUntilCancelled("c", nil))
	if got := strings.Join(unfinishedIDs(m), ","); got != "a,b,c" {
		t.Fatalf("unfinished = %q, want a,b,c", got)
	}

	m.RunNext()
	if got := strings.Join(unfinishedIDs(m), ","); got != "a,b,c" {
		t.Fatalf("with a current task, unfinished = %q, want a,b,c", got)
	}
	if title := m.Unfinished()[0].Title; title != "Task a" {
		t.Errorf("title = %q, want Task a", title)
	}

	m.CancelAll()
	reader := m.RunNext()
	if _, ok := reader().(TaskCompletedMsg); !ok {
		t.Fatal("want a's completion")
	}
	if got := strings.Join(unfinishedIDs(m), ","); got != "" {
		t.Fatalf("after the completion, unfinished = %q, want none", got)
	}
}

// CancelAll ends the running task and drops the queue: the queued task never
// starts, and the manager goes idle once the completion is handled.
func TestManager_CancelAllEndsRunningTaskAndDropsQueue(t *testing.T) {
	m := NewManager(10)
	var ranB int32
	m.Enqueue(holdUntilCancelled("a", nil))
	m.Enqueue(holdUntilCancelled("b", &ranB))
	m.RunNext()

	done := make(chan tea.Msg, 1)
	reader := m.RunNext()
	go func() { done <- reader() }()
	m.CancelAll()

	msg := <-done
	comp, ok := msg.(TaskCompletedMsg)
	if !ok {
		t.Fatalf("want TaskCompletedMsg, got %T", msg)
	}
	if comp.ID != "a" || !errors.Is(comp.Err, context.Canceled) {
		t.Fatalf("completion = %+v, want a cancelled a", comp)
	}
	if cmd := m.RunNext(); cmd != nil {
		t.Fatal("RunNext after the cancel started a queued task")
	}
	if !m.Idle() {
		t.Fatal("manager is not idle after the cancel")
	}
	if atomic.LoadInt32(&ranB) != 0 {
		t.Fatal("queued task b ran")
	}
}

// A task cancelled before its first reader calls Run ends without running.
func TestManager_CancelAllBeforeRunNeverCallsRun(t *testing.T) {
	m := NewManager(10)
	var ran int32
	m.Enqueue(holdUntilCancelled("a", &ran))
	m.RunNext()
	m.CancelAll()

	reader := m.RunNext()
	comp, ok := reader().(TaskCompletedMsg)
	if !ok {
		t.Fatal("want a completion")
	}
	if !errors.Is(comp.Err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", comp.Err)
	}
	if atomic.LoadInt32(&ran) != 0 {
		t.Fatalf("Run was called %d times after the cancel, want 0", ran)
	}
}
