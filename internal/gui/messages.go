package gui

import (
	"time"

	"lazybrew/internal/brew"
	"lazybrew/internal/gui/modal"
	"lazybrew/internal/gui/task"
)

// Task message re-exports — types defined in internal/gui/task/
type TaskStartedMsg = task.TaskStartedMsg
type TaskOutputMsg = task.TaskOutputMsg
type TaskCompletedMsg = task.TaskCompletedMsg

// quitTimeoutMsg ends a quit that waits on brew after quitTimeout.
type quitTimeoutMsg struct{}

type DataLoadedMsg struct {
	// launch marks a read the launch started (Init). Once a stale update's
	// refresh has been issued, such a read is dropped: it holds the metadata the
	// update replaces, and the refresh reads the panels again.
	launch bool
	// refresh marks a read the refresh started (RefreshMsg). Only these landings
	// count down the refresh, so a lazy load or a reload landing mid-refresh
	// cannot end it early.
	refresh bool
	// gen is the panel's read generation the read was issued under (panelData.readGen).
	// A landing whose gen is not the panel's latest is stale.
	gen int

	PanelID  PanelID
	Items    []string
	Formulae []brew.Formula
	Casks    []brew.Cask
	// Taps and Trusted build the Taps list; Items is not read for it.
	Taps []brew.Tap
	// TrustUnknown is set when the Taps read got no tap-info: Taps holds names
	// only, so their trust state is not known (v2-10 AC-00).
	TrustUnknown bool
	// Trusted is the Taps list's trusted formulae, casks and commands (trustedRows
	// order). TrustErr is the trust read's error: the taps still load without it.
	Trusted  []brew.TrustEntry
	TrustErr error
	Services []brew.Service
	// ServiceInfo is the Services Info view's data: `brew services info`. It is
	// empty when that read failed, and the Info view then shows the list's fields.
	ServiceInfo []brew.ServiceInfo
	// ServiceInfoErr is the reason the Services info read failed. The panel is
	// still loaded: the Info view falls back to the list's fields and says so.
	ServiceInfoErr error
	// Summary is set by the status dashboard load only: the typed facts the
	// sidebar rows, the header counts and the dashboard cards are built from.
	Summary statusSummary
	Err     error
}

type TabContentMsg struct {
	PanelID  PanelID
	TabIndex int
	ItemName string
	Content  string
	Err      error
	// Count is how many formulae the Missing read found with something missing.
	Count int
	// gen is the tabFetching entry the read was started under (Model.tabGen).
	gen int
}

// tabSettledMsg ends the wait for the cursor to rest on a per-row tab. gen is
// the Model.tabSettle the wait was started under.
type tabSettledMsg struct {
	gen int
}

// CleanupPreviewMsg is the Cleanup tab's read: `brew cleanup -n`, parsed. gen is
// the previewCache gen the read was started under (FB9).
type CleanupPreviewMsg struct {
	Preview brew.CleanupPreview
	Err     error
	gen     int
}

// AutoremovePreviewMsg is the Unused tab's read: `brew autoremove -n`, parsed.
// gen is the previewCache gen the read was started under (FB9).
type AutoremovePreviewMsg struct {
	Preview brew.AutoremovePreview
	Err     error
	gen     int
}

// VulnsMsg is the result of the Vulns tab's check: brew's report, or the error
// that stopped it.
type VulnsMsg struct {
	Report brew.VulnReport
	Err    error
}

type SearchDoneMsg struct {
	Results []string
	Raw     []brew.SearchResult
	Err     error
	// gen is the searchGen the search was run under: a search a newer one has
	// superseded is dropped when it lands.
	gen int
	// marks is the remarkGen the search was run under: when a write has ended
	// since, the rows' installed marks are read again.
	marks int
}

// SearchMarksMsg carries the installed marks re-read for the rows of the last
// search, in the rows' order. gen is the remarkGen the read was issued under.
type SearchMarksMsg struct {
	Results []brew.SearchResult
	gen     int
}

// SearchInfoLoadedMsg is the info read of one search row. Name is the row's name,
// isCask its kind (a name can be both a formula and a cask, D1), and gen the
// searchGen the read was asked under; the handler drops a read that no longer
// matches the selected row or the search (FB10).
type SearchInfoLoadedMsg struct {
	Content string
	Err     error
	Name    string
	isCask  bool
	gen     int
	// marks is the remarkGen the read started under, as in SearchDoneMsg.
	marks int
}

// RefreshMsg asks the app to refresh its panels.
//
// LoadOutdated marks the paths allowed to shell out to `brew outdated`: the
// user pressing R, and the end of a brew update, which leaves the count stale
// otherwise. Every other emitter (the auto-refresh tick, the install/uninstall
// paths, other task completions) leaves it false, so those refreshes read the
// outdated entries from the cache only and the dashboard never triggers a
// `brew outdated` call on its own.
//
// ReloadDiagnostics works the same way for `brew doctor` and `brew config`,
// the slowest reads: only the R key sets it. Other refreshes reuse the cached
// results.
//
// Task is the ID of the task that ended, "" for a full refresh. It narrows the
// panels the refresh reads again (taskPanels).
type RefreshMsg struct {
	Task              string
	LoadOutdated      bool
	ReloadDiagnostics bool
	// Quiet drops the "Data refreshed" toast at the refresh's end, so the
	// error toast of the failed write that asked for it stays (FB4).
	Quiet bool
}

// servicesReloadMsg reloads the Services panel alone, after a services task
// fails or is cancelled. Unlike RefreshMsg it shows no "Data refreshed" toast,
// so the error toast stays the last word (F-r1-02).
type servicesReloadMsg struct{}

// tapsReloadMsg reloads the Taps panel alone, after a taps write fails or is
// cancelled. Like servicesReloadMsg it shows no "Data refreshed" toast.
type tapsReloadMsg struct{}

// opAutoCloseMsg is the timer of a successful operation. It names the operation
// it is for, so a timer that fires after a newer operation started closes
// nothing.
type opAutoCloseMsg struct {
	op *Operation
}

type UpdateTickMsg struct{}

type StartUpdateMsg struct{}

// lastUpdateMsg is the launch read of when brew last updated. err is set when
// the read failed; auto mode then treats the update as stale.
type lastUpdateMsg struct {
	at  time.Time
	err error
}

// SudoRunDoneMsg is a failed step run again in the terminal, once the command
// has exited. Err is nil on success.
type SudoRunDoneMsg struct {
	ID    string
	Title string
	Args  []string
	Err   error
}

// DepCheckMsg is an uninstall or zap question, once brew has said what
// depends on the package. Target is the package the question names. gen is the
// dialog it answers (Model.depCheckGen when the check started).
type DepCheckMsg struct {
	gen     int
	Target  mutTarget
	Message string
	Kind    modal.ActionKind
	Detail  string
}

// autoRefreshTickMsg is delivered by tea.Tick so Update can evaluate
// pause-on-interaction against the *current* model (not a stale copy
// captured when the tick was scheduled).
type autoRefreshTickMsg struct {
	at time.Time
}

// autoRefreshPausedMsg signals that the auto-refresh tick observed a
// recent key press and rescheduled itself. The handler converts this
// back into a follow-up tick (armAutoRefresh) so the next tick re-evaluates.
type autoRefreshPausedMsg struct{}

// doctorLoadedMsg is a brew doctor read for the Status Health card. It runs
// apart from the dashboard's other reads, so the dashboard lands without
// waiting for it. gen is the read's generation (Model.doctorGen); launch and
// refresh mark it as DataLoadedMsg's flags do.
type doctorLoadedMsg struct {
	gen      int
	launch   bool
	refresh  bool
	warnings []brew.DoctorWarning
	err      error
}
