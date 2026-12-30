package gui

import (
	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/gui/modal"
	"lazybrew/internal/gui/style"
)

// spinning is whether anything on screen draws the spinner or counts time, or
// a read the screen waits on is out. The spinner's chain runs only while it is
// true (followSpin), so an idle screen draws nothing on its own.
func (m Model) spinning() bool {
	if m.quitting || m.isUpdating || m.refreshing > 0 || m.doctorPending || m.vulns.status == vulnsRunning {
		return true
	}
	// A running operation draws its spinner and counts its seconds.
	if m.opState != nil && m.opState.Status == opRunning {
		return true
	}
	if len(m.tabFetching) > 0 || m.previews.cleanupFetching || m.previews.unusedFetching {
		return true
	}
	if m.logOnlyReads > 0 || m.logsLoading() || m.dependencyCheckPending() {
		return true
	}
	for _, p := range m.panels {
		if m.updating(p) {
			return true
		}
	}
	return m.tabAwaitingContent()
}

// logsLoading is whether the Logs tab of Services shows its spinner for a log
// the view has not read yet.
func (m Model) logsLoading() bool {
	return m.logsShown() && m.logPath() != "" && !m.logs.loaded
}

// dependencyCheckPending is whether a dialog waits for its dependency check. The
// check is a read in flight; the dialog itself draws no spinner.
func (m Model) dependencyCheckPending() bool {
	c, ok := m.activeModal.(*modal.ConfirmModal)
	return ok && c.Pending()
}

// tabAwaitingContent is whether the active tab draws its spinner for content it
// does not have yet: a brew-backed tab with nothing in tabContent, or the Cleanup
// and Unused previews before brew's dry run has landed. It follows renderContent.
func (m Model) tabAwaitingContent() bool {
	panel := m.panels[m.activePanel]
	if m.opCovers() || panel.loading || panel.err != nil {
		return false
	}
	if isPreviewTab(m.activePanel, m.activeTab) {
		if m.activeTab == statusCleanupTab {
			return !m.previews.cleanupLoaded()
		}
		return !m.previews.unusedLoaded()
	}
	if !needsTabFetch(m.activePanel, m.activeTab) {
		return false
	}
	name := tabItemName(panel)
	if name == "" {
		return false
	}
	_, ok := m.tabContent[tabKey(m.activePanel, m.activeTab, name)]
	return !ok
}

// spinCmd starts the spinner's chain when something spins and no tick is in
// flight. spinTicking is the one flag that says so, and it is set on the model
// the caller returns.
func (m *Model) spinCmd() tea.Cmd {
	if m.spinTicking || !m.spinning() {
		return nil
	}
	m.spinTicking = true
	return m.spinner.Tick
}

// followSpin starts the spinner's chain after a message, on the model the
// update returned: a value or a pointer, as followLogs handles them.
func followSpin(next tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	switch nm := next.(type) {
	case *Model:
		c := nm.spinCmd()
		return nm, tea.Batch(cmd, c)
	case Model:
		c := nm.spinCmd()
		return nm, tea.Batch(cmd, c)
	}
	return next, cmd
}

// busyText says what is being waited for: the word, then the spinner, whose dots
// stand for the ellipsis.
func (m Model) busyText(word string) string {
	return style.SubtleText.Render(word+" ") + m.spinner.View()
}
