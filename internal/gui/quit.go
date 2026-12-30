package gui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/gui/modal"
)

// quitTimeout is how long a quit waits for brew to end before it exits anyway.
// It is longer than brew's interruptGrace, so brew is never left running. A
// variable so tests can shorten it.
var quitTimeout = 13 * time.Second

// requestQuit answers q and ctrl+c outside a text box. Nothing unfinished quits
// at once. A lone `brew update` stops without a dialog: it is safe to stop.
// Anything else asks first.
func (m Model) requestQuit() (tea.Model, tea.Cmd) {
	left := m.tasks.Unfinished()
	if len(left) == 0 {
		return m, tea.Quit
	}
	if len(left) == 1 && left[0].ID == "brew-update" {
		return m.stopForQuit()
	}

	message := left[0].Title + " is still running. Quit anyway?"
	if n := len(left) - 1; n > 0 {
		message = fmt.Sprintf("%s is still running, %d more waiting. Quit anyway?", left[0].Title, n)
	}
	m.pendingAction = "quit"
	m.activeModal = modal.NewConfirmModal(modal.ActionDanger, "Quit", message).
		WithDetail("Stops brew partway through. Waiting tasks are dropped.")
	return m, nil
}

// stopForQuit cancels brew and its queue, and exits once the running task
// completes or quitTimeout passes, whichever comes first.
func (m *Model) stopForQuit() (tea.Model, tea.Cmd) {
	m.quitting = true
	m.tasks.CancelAll()
	if m.opState != nil && m.opState.Running() {
		m.opState.Cancelling = true
	}
	toast := m.setToast("Stopping brew…", modal.ToastInfo)
	timeout := tea.Tick(quitTimeout, func(time.Time) tea.Msg { return quitTimeoutMsg{} })
	return *m, tea.Batch(toast, timeout)
}
