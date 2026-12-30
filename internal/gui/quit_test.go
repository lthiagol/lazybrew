package gui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/gui/modal"
)

// startHeld enqueues a write that blocks until it is released or cancelled,
// starts it as the event loop does, and returns the model, the write's context
// and a channel that gets its completion. The completion is read on a goroutine,
// so the write stays in flight until the test releases or cancels it.
func startHeld(t *testing.T, m *Model, id, title string, release <-chan struct{}) (*Model, context.Context, <-chan tea.Msg) {
	t.Helper()
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	ctxCh := make(chan context.Context, 1)
	tk := errTask(id, title, func(ctx context.Context) error {
		ctxCh <- ctx
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	start := m.enqueue(tk)
	if start == nil {
		t.Fatalf("%s did not start", id)
	}
	nm, reader := m.Update(start())
	m = asModel(nm)
	done := make(chan tea.Msg, 1)
	go func() { done <- reader() }()
	t.Cleanup(func() { m.tasks.CancelAll() })
	return m, <-ctxCh, done
}

// awaitCompletion returns the completion the held write sends.
func awaitCompletion(t *testing.T, done <-chan tea.Msg) tea.Msg {
	t.Helper()
	select {
	case msg := <-done:
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("the write did not complete")
	}
	return nil
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

var keyCtrlC = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}

// q while a write runs asks first and cancels nothing.
func TestQuitWhileWriteRunningAsksAndCancelsNothing(t *testing.T) {
	m, ctx, done := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", nil)
	m, _ = pressKeyOn(m, "q")

	if _, ok := m.activeModal.(*modal.ConfirmModal); !ok {
		t.Fatalf("q should open the quit confirm, modal = %T", m.activeModal)
	}
	if m.pendingAction != "quit" {
		t.Errorf("pendingAction = %q, want quit", m.pendingAction)
	}
	if view := screenText(m); !containsAll(view, "Toggle pin a is still running. Quit anyway?", "Stops brew partway through. Waiting tasks are dropped.") {
		t.Fatalf("the quit dialog text is wrong:\n%s", view)
	}
	if ctx.Err() != nil {
		t.Fatalf("q cancelled the write: %v", ctx.Err())
	}
	select {
	case <-done:
		t.Fatal("q ended the write")
	default:
	}
}

// The quit dialog's count of waiting tasks.
func TestQuitDialogCountsWaitingTasks(t *testing.T) {
	m, _, _ := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", nil)
	m.enqueue(errTask("pin:b", "Toggle pin b", func(context.Context) error { return nil }))
	m, _ = pressKeyOn(m, "q")

	if view := screenText(m); !containsAll(view, "Toggle pin a is still running, 1 more waiting. Quit anyway?") {
		t.Fatalf("the dialog should count the waiting task:\n%s", view)
	}
}

// n and esc close the quit dialog and leave the write running.
func TestQuitDialogNAndEscKeepTheWriteRunning(t *testing.T) {
	for _, key := range []string{"n", "esc"} {
		m, ctx, done := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", nil)
		m, _ = pressKeyOn(m, "q")
		if key == "esc" {
			m, _ = pressKeyOn(m, "esc")
		} else {
			m, _ = pressKeyOn(m, key)
		}
		if m.activeModal != nil {
			t.Errorf("%s: the dialog is still open", key)
		}
		if m.pendingAction != "" || m.quitting {
			t.Errorf("%s: pendingAction = %q quitting = %v, want none", key, m.pendingAction, m.quitting)
		}
		if ctx.Err() != nil {
			t.Errorf("%s: the write was cancelled: %v", key, ctx.Err())
		}
		select {
		case <-done:
			t.Errorf("%s: the write ended", key)
		default:
		}
	}
}

// y cancels the write, drops the queue, and quits only once the completion lands.
func TestQuitYesCancelsWriteDropsQueueThenQuits(t *testing.T) {
	m, ctx, done := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", nil)
	m.enqueue(errTask("pin:b", "Toggle pin b", func(context.Context) error { return nil }))
	m, _ = pressKeyOn(m, "q")

	m, _ = pressKeyOn(m, "y")
	if ctx.Err() == nil {
		t.Fatal("y did not cancel the write")
	}
	if !m.quitting {
		t.Fatal("y should start the stop")
	}
	for _, left := range m.tasks.Unfinished() {
		if left.ID == "pin:b" {
			t.Fatal("y left the queued pin:b in the queue")
		}
	}
	if got := lastToastText(m); got != "Stopping brew…" {
		t.Errorf("toast = %q, want Stopping brew…", got)
	}

	nm, cmd := m.Update(awaitCompletion(t, done))
	if !isQuit(cmd) {
		t.Fatal("the completion should quit")
	}
	if !modelOf(nm).quitting {
		t.Error("the model should still be quitting")
	}
}

// The completion of a write that was cancelled before it started: it quits,
// with no RunNext behind it, so nothing queued starts.
func TestCompletionWhileQuittingStartsNothing(t *testing.T) {
	m, _, _ := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", nil)
	m.enqueue(errTask("pin:b", "Toggle pin b", func(context.Context) error { return nil }))
	m.quitting = true

	_, cmd := m.Update(TaskCompletedMsg{ID: "pin:a"})
	if cmd == nil {
		t.Fatal("a completion while quitting should quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("completion while quitting returned %T, want only tea.Quit", cmd())
	}
}

// The stop waits quitTimeout for brew, then quits even if brew has not ended.
func TestQuitTimeoutQuits(t *testing.T) {
	old := quitTimeout
	quitTimeout = 10 * time.Millisecond
	t.Cleanup(func() { quitTimeout = old })

	m, _, _ := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", nil)
	m, _ = pressKeyOn(m, "q")
	m, cmd := pressKeyOn(m, "y")

	// Run the stop's commands off this goroutine, expanding batches: the
	// timeout is the one that reports quitTimeoutMsg. The toast's own tick
	// may take longer than the test, so its result is simply not read.
	results := make(chan tea.Msg, 8)
	var run func(c tea.Cmd)
	run = func(c tea.Cmd) {
		go func() {
			msg := c()
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, next := range batch {
					run(next)
				}
				return
			}
			results <- msg
		}()
	}
	run(cmd)
	deadline := time.After(5 * time.Second)
	for timedOut := false; !timedOut; {
		select {
		case msg := <-results:
			_, timedOut = msg.(quitTimeoutMsg)
		case <-deadline:
			t.Fatal("the timeout did not fire")
		}
	}

	_, cmd = m.Update(quitTimeoutMsg{})
	if !isQuit(cmd) {
		t.Fatal("the timeout should quit")
	}
}

// ctrl+c in the quit dialog ends the quit at once, and cancels the write.
func TestCtrlCInQuitDialogQuitsAtOnce(t *testing.T) {
	m, ctx, _ := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", nil)
	m, _ = pressKeyOn(m, "q")

	_, cmd := m.Update(keyCtrlC)
	if !isQuit(cmd) {
		t.Fatal("ctrl+c in the dialog should quit")
	}
	if ctx.Err() == nil {
		t.Fatal("ctrl+c should cancel the write")
	}
}

// ctrl+c while the stop waits quits at once, without the timeout.
func TestCtrlCWhileStoppingQuitsAtOnce(t *testing.T) {
	m, ctx, _ := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", nil)
	m, _ = pressKeyOn(m, "q")
	m, _ = pressKeyOn(m, "y")

	_, cmd := m.Update(keyCtrlC)
	if !isQuit(cmd) {
		t.Fatal("ctrl+c while stopping should quit")
	}
	if ctx.Err() == nil {
		t.Fatal("the write should stay cancelled")
	}
}

// ctrl+c with another dialog open does what it did: the dialog ignores it, and
// the write keeps running.
func TestCtrlCWithOtherDialogIsIgnored(t *testing.T) {
	m, ctx, _ := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", nil)
	m.activeModal = modal.NewConfirmModal(modal.ActionDanger, "Untap", "Untap tap?")

	m, cmd := pressKeyOn(m, "ctrl+c")
	if isQuit(cmd) {
		t.Fatal("ctrl+c quit with another dialog open")
	}
	if m.activeModal == nil {
		t.Error("the other dialog closed")
	}
	if ctx.Err() != nil {
		t.Errorf("ctrl+c cancelled the write: %v", ctx.Err())
	}
}

// A lone brew update stops without a dialog.
func TestBrewUpdateAloneStopsWithoutDialog(t *testing.T) {
	m, ctx, done := startHeld(t, newTestModel(), "brew-update", "brew update", nil)
	m, _ = pressKeyOn(m, "q")

	if m.activeModal != nil {
		t.Fatal("a lone brew update should not open a dialog")
	}
	if !m.quitting || ctx.Err() == nil {
		t.Fatalf("q should stop brew update: quitting=%v cancelled=%v", m.quitting, ctx.Err() != nil)
	}
	if got := lastToastText(m); got != "Stopping brew…" {
		t.Errorf("toast = %q, want Stopping brew…", got)
	}
	_, cmd := m.Update(awaitCompletion(t, done))
	if !isQuit(cmd) {
		t.Fatal("the update's completion should quit")
	}
}

// A brew update with a write queued behind it asks, as any other write does.
func TestBrewUpdateWithQueuedWriteAsks(t *testing.T) {
	m, ctx, _ := startHeld(t, newTestModel(), "brew-update", "brew update", nil)
	m.enqueue(errTask("pin:b", "Toggle pin b", func(context.Context) error { return nil }))
	m, _ = pressKeyOn(m, "q")

	if view := screenText(m); !containsAll(view, "brew update is still running, 1 more waiting. Quit anyway?") {
		t.Fatalf("the dialog should ask:\n%s", view)
	}
	if ctx.Err() != nil {
		t.Fatal("q cancelled the update")
	}
}

// Nothing starts while a quit stops brew: keys are ignored, a new task is
// refused without a toast, and an update that is refused clears its flag.
func TestNothingStartsWhileQuitting(t *testing.T) {
	m, _, _ := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", nil)
	m, _ = pressKeyOn(m, "q")
	m, _ = pressKeyOn(m, "y")
	before := lastToastText(m)

	m, cmd := pressKeyOn(m, "R")
	if cmd != nil {
		t.Error("a key while quitting returned a command")
	}
	if c := m.enqueue(errTask("pin:c", "Toggle pin c", func(context.Context) error { return nil })); c != nil {
		t.Error("a task enqueued while quitting returned a command")
	}
	if got := lastToastText(m); got != before {
		t.Errorf("toast = %q, want the stop's toast %q unchanged", got, before)
	}
	for _, left := range m.tasks.Unfinished() {
		if left.ID == "pin:c" {
			t.Error("the refused pin:c was queued")
		}
	}

	m.isUpdating = true
	m.beginUpdate()
	if m.isUpdating {
		t.Error("a refused update should clear isUpdating")
	}
}

// q in the search box types while it has text; on an empty box it quits.
func TestSearchBoxQTypesWhileItHasText(t *testing.T) {
	m := newTestModel()
	m.searchInput.Focus()
	m = typeText(m, "abc")
	m, cmd := pressKeyOn(m, "q")

	if got := m.searchInput.Value(); got != "abcq" {
		t.Fatalf("search box = %q, want abcq", got)
	}
	if m.quitting || m.activeModal != nil || isQuit(cmd) {
		t.Fatal("q typed into the search box must not quit or open a dialog")
	}
}

func TestSearchBoxQOnEmptyBoxQuits(t *testing.T) {
	m := newTestModel()
	m.searchInput.Focus()
	_, cmd := pressKeyOn(m, "q")
	if !isQuit(cmd) {
		t.Fatal("q on an empty search box should quit")
	}
}

// y on the quit dialog quits at once when the write has ended in the meantime.
func TestQuitYesAfterTheWriteEndedQuits(t *testing.T) {
	release := make(chan struct{})
	m, _, done := startHeld(t, newTestModel(), "pin:a", "Toggle pin a", release)
	m, _ = pressKeyOn(m, "q")

	close(release)
	nm, _ := m.Update(awaitCompletion(t, done))
	m = modelOf(nm)
	m, cmd := pressKeyOn(m, "y")
	if !isQuit(cmd) {
		t.Fatal("y after the write ended should quit")
	}
}

// containsAll is whether s holds every part.
func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

// Esc on a running write says that brew is cleaning up, until it has ended.
func TestEscShowsTheWriteIsCancelling(t *testing.T) {
	m := newTestModel()
	m.opState = &Operation{Title: "install jq", Status: opRunning, Started: time.Now()}
	if row := ansi.Strip(m.operationStatus(m.opState, 80)); !strings.Contains(row, "Esc to cancel") {
		t.Fatalf("row = %q", row)
	}
	m = sendKey(m, "esc")
	if row := ansi.Strip(m.operationStatus(m.opState, 80)); !strings.Contains(row, "Cancelling…") || strings.Contains(row, "Esc to cancel") {
		t.Fatalf("after Esc the row = %q, want Cancelling…", row)
	}
}
