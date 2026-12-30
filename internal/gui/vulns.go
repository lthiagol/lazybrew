package gui

import (
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/presentation"
	"lazybrew/internal/gui/style"
)

// brewVulnsTimeout bounds `brew vulns`. It queries OSV.dev over the network for
// every installed formula, so it is far slower than the local reads and gets its
// own budget rather than brewReadTimeout.
var brewVulnsTimeout = 2 * time.Minute

// vulnsHint is the line the Vulns tab shows until the check has run, and again
// after a failed one.
const vulnsHint = "Press v to check installed formulae for known vulnerabilities (queries OSV.dev)"

// vulnsStatus is where the Vulns tab's check stands.
type vulnsStatus int

const (
	vulnsNotRun vulnsStatus = iota
	vulnsRunning
	vulnsDone
	vulnsFailed
)

// vulnsState is the Vulns tab's check: its status, the report of the last run
// that finished, and the error of the last run that failed. stale is set when a
// package write ends after the check started; a new check clears it.
type vulnsState struct {
	status vulnsStatus
	report brew.VulnReport
	err    error
	stale  bool
}

// checkVulns opens the Vulns tab and starts the check. A check already running
// is left to finish: a second v only shows the tab.
func (m Model) checkVulns() (tea.Model, tea.Cmd) {
	m.activeTab = statusVulnsTab
	if m.vulns.status == vulnsRunning {
		return m, nil
	}
	m.vulns = vulnsState{status: vulnsRunning}
	return m, vulnsCmd(m.client)
}

// vulnsCmd runs brew vulns as a bounded read and returns its VulnsMsg. It is a
// read, so it does not go through the task manager.
func vulnsCmd(client *brew.Client) tea.Cmd {
	return func() tea.Msg {
		report, err := boundedRead(brewVulnsTimeout, "vulns", client.Diagnostics.VulnsReport)
		return VulnsMsg{Report: report, Err: err}
	}
}

// vulnsTabView is the Vulns tab: the hint until a check runs, the spinner while
// it runs, then the report, or brew's error line and the hint. A report that
// predates the last package change starts with a line that says so.
func (m Model) vulnsTabView(width int) string {
	switch m.vulns.status {
	case vulnsRunning:
		return m.busyText("Checking")
	case vulnsDone:
		report := m.vulnsReportView(m.vulns.report, width)
		if !m.vulns.stale {
			return report
		}
		line := presentation.WithIcon(m.icons.Warn, "Scanned before the last change. Press "+stVulns.key+" to scan again.")
		return style.WarningText.Render(line) + "\n" + report
	case vulnsFailed:
		return style.ErrorText.Render(vulnsErrorLine(m.vulns.err)) + "\n" + style.SubtleText.Render(vulnsHint)
	}
	return style.SubtleText.Render(vulnsHint)
}

// vulnsErrorLine is brew's own first error line, or the error's text when brew
// wrote no stderr.
func vulnsErrorLine(err error) string {
	var exit *brew.BrewExitError
	if errors.As(err, &exit) {
		if line := brewMessage(exit.Stderr); line != "" {
			return line
		}
	}
	return err.Error()
}
