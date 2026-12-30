package gui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"lazybrew/internal/config"
	"lazybrew/internal/gui/anim"
	"lazybrew/internal/gui/modal"
	"lazybrew/internal/gui/style"
)

const (
	minTerminalWidth  = 80
	minTerminalHeight = 24
)

func (m Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.cfg.Brew.UpdateOnStart == config.UpdateAlways {
		// The launch read runs beside the update, as auto mode's does, so the
		// dashboard shows while brew update fetches. The update's refresh
		// replaces it, and a read that lands after that refresh is dropped.
		cmds = append(cmds, m.launchReadCmds()...)
		cmds = append(cmds, func() tea.Msg { return StartUpdateMsg{} })
	} else {
		// M12: Init only fetches the active panel (default = Status,
		// which doubles as the dashboard). With gui.preload the other
		// panels then load in the background once Status has landed
		// (preload.go); otherwise they lazy-load on first switch via
		// lazyLoadPanel().
		cmds = append(cmds, m.launchReadCmds()...)
		// Auto mode reads when brew last updated while the panel above loads.
		// The read decides whether `brew update` runs (lastUpdateMsg).
		if m.cfg.Brew.UpdateOnStart == config.UpdateAuto {
			cmds = append(cmds, m.lastUpdateCmd())
		}
	}
	// The update ticker redraws the "updated … ago" badge under every
	// update_on_start setting.
	cmds = append(cmds, m.updateTickerCmd())
	// Init starts the one auto-refresh chain, with or without update_on_start.
	if tick := m.autoRefreshCmd(); tick != nil {
		cmds = append(cmds, tick)
	}
	cmds = append(cmds, func() tea.Msg { return m.spinner.Tick() })
	return tea.Batch(cmds...)
}

// launchReadCmds are the launch reads: the Status dashboard and, without an
// update at launch, its doctor read, or the active panel when it is not Status.
// With an update, the doctor waits for it (launchDoctor, the update's end).
func (m Model) launchReadCmds() []tea.Cmd {
	if m.activePanel == PanelStatus {
		cmds := []tea.Cmd{launchRead(fetchStatusData(m.client, false))}
		// Doctor is its own read, generation 0, so the dashboard lands
		// without waiting for it.
		if m.cfg.Brew.UpdateOnStart == config.UpdateNever {
			cmds = append(cmds, launchRead(fetchDoctor(m.client, 0)))
		}
		return cmds
	}
	return []tea.Cmd{launchRead(fetchPanelData(m.client, m.activePanel))}
}

// launchRead marks the data a launch read returns, so that Update can drop it
// once a stale update's refresh has been issued (DataLoadedMsg.launch).
func launchRead(read tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		msg := read()
		switch data := msg.(type) {
		case DataLoadedMsg:
			data.launch = true
			return data
		case doctorLoadedMsg:
			data.launch = true
			return data
		}
		return msg
	}
}

// refreshRead marks the data a refresh read returns, so that landData counts
// only the landings the refresh waits for (DataLoadedMsg.refresh).
func refreshRead(read tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		msg := read()
		switch data := msg.(type) {
		case DataLoadedMsg:
			data.refresh = true
			return data
		case doctorLoadedMsg:
			data.refresh = true
			return data
		}
		return msg
	}
}

// lastUpdateCmd reads when brew last updated. It is the launch check of auto
// mode; its result is a lastUpdateMsg.
func (m Model) lastUpdateCmd() tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), brewReadTimeout)
		defer cancel()
		at, err := client.Diagnostics.LastUpdate(ctx)
		return lastUpdateMsg{at: at, err: err}
	}
}

// updateIsStale is the auto-mode test: brew's last update is unknown, unreadable
// or older than brew.update_stale_hours.
func (m Model) updateIsStale(msg lastUpdateMsg) bool {
	if msg.err != nil || msg.at.IsZero() {
		return true
	}
	return time.Since(msg.at) >= time.Duration(m.cfg.Brew.UpdateStaleHours)*time.Hour
}

// updatePending is true while the launch update has not settled: under auto,
// while the check has not decided whether to update or the update runs; under
// always, until the launch update has completed, failed or been refused. The
// preload waits for it, so the preload reads the metadata the update has just
// fetched.
func (m Model) updatePending() bool {
	switch m.cfg.Brew.UpdateOnStart {
	case config.UpdateAuto:
		return !m.updateChecked || m.isUpdating
	case config.UpdateAlways:
		return !m.updateSettled
	}
	return false
}

// preloadAfterCheck starts the preload when the launch check has found brew
// fresh, and the Status dashboard landed before the check did. A Status load
// that lands after the check starts the preload itself (DataLoadedMsg).
func (m *Model) preloadAfterCheck() tea.Cmd {
	if !m.cfg.GUI.Preload || m.preload.started || !m.panels[PanelStatus].loaded || m.updatePending() {
		return nil
	}
	return tea.Batch(m.startPreload()...)
}

// updateTickInterval is how often the update ticker redraws the header badge: once
// a minute, the smallest unit an age shows.
var updateTickInterval = time.Minute

// updateTickDelay is the wait for the next tick: until the header's age turns, so
// the badge is never a minute behind.
func (m Model) updateTickDelay(now time.Time) time.Duration {
	if m.lastUpdate.IsZero() {
		return updateTickInterval
	}
	return updateTickInterval - max(0, now.Sub(m.lastUpdate))%updateTickInterval
}

func (m Model) updateTickerCmd() tea.Cmd {
	return tea.Tick(m.updateTickDelay(time.Now()), func(t time.Time) tea.Msg {
		return UpdateTickMsg{}
	})
}

// armUpdateTicker starts the next update tick unless one is already in flight.
func (m *Model) armUpdateTicker() tea.Cmd {
	if m.updateTicking {
		return nil
	}
	m.updateTicking = true
	return m.updateTickerCmd()
}

// armAutoRefresh starts the next auto-refresh tick unless one is already in
// flight. Only the tick and paused handlers and Init arm it, so a refresh
// cannot start a second chain.
func (m *Model) armAutoRefresh() tea.Cmd {
	if m.autoRefreshTicking {
		return nil
	}
	tick := m.autoRefreshCmd()
	m.autoRefreshTicking = tick != nil
	return tick
}

// autoRefreshCmd schedules the next auto-refresh tick. The tick delivers
// autoRefreshTickMsg so Update can evaluate pause-on-interaction against
// the live model (M12 AC-03) — never capture Model in the Tick closure.
func (m Model) autoRefreshCmd() tea.Cmd {
	if m.cfg.GUI.AutoRefreshSeconds <= 0 {
		return nil
	}
	d := time.Duration(m.cfg.GUI.AutoRefreshSeconds) * time.Second
	return tea.Tick(d, func(t time.Time) tea.Msg {
		return autoRefreshTickMsg{at: t}
	})
}

// evaluateAutoRefresh decides whether to pause or refresh. Pure w.r.t.
// model fields; callers apply the returned msg via Update.
func (m Model) evaluateAutoRefresh(now time.Time) tea.Msg {
	pause := m.cfg.GUI.AutoRefreshPause
	if pause > 0 && !m.lastKeyAt.IsZero() && now.Sub(m.lastKeyAt) < pause {
		return autoRefreshPausedMsg{}
	}
	return RefreshMsg{}
}

// finishedMutation is what a finished write leaves behind on success: the
// toast, the refresh of the panels it can change, and the close of its Operation
// after 2 s. The task manager's completion and a retry in the terminal
// (terminal_retry.go) both end here. A task that changes nothing brew reads
// starts no refresh.
func (m Model) finishedMutation(id, title string) (tea.Model, tea.Cmd) {
	closeCmd := m.autoCloseCmd()
	var toastTick tea.Cmd
	if title != "" {
		text := title + " completed"
		// The view closes by itself, so the toast says where the file is too.
		if op := m.opState; id == brewfileDumpID && op != nil && op.TaskID == id && len(op.Lines) > 0 {
			if last := op.Lines[len(op.Lines)-1]; strings.HasPrefix(last, brewfileSaved) {
				text = last
			}
		}
		toastTick = m.setToast(text, modal.ToastSuccess)
	}
	cmds := []tea.Cmd{
		m.tasks.RunNext(),
		closeCmd,
	}
	if taskPanels(id) != nil {
		cmds = append(cmds, func() tea.Msg { return RefreshMsg{Task: id} })
	}
	if toastTick != nil {
		cmds = append(cmds, toastTick)
	}
	return m, tea.Batch(cmds...)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.animate(msg)
	// The log goes first: a move to another service starts its read, which the
	// spinner then sees.
	next, cmd = followLogs(next, cmd)
	return followSpin(next, cmd)
}

// followLogs brings the Logs view in step with the model once an update is
// done, and adds the read that step starts to the update's own command.
func followLogs(next tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	switch nm := next.(type) {
	case *Model:
		c := nm.syncLogs()
		return nm, tea.Batch(cmd, c)
	case Model:
		c := nm.syncLogs()
		return nm, tea.Batch(cmd, c)
	}
	return next, cmd
}

// animate runs the update with the motion layer around the message switch.
func (m Model) animate(msg tea.Msg) (tea.Model, tea.Cmd) {
	// With the motion off nothing is animated: the update is the message
	// switch, with no copy of the animated values and no motion work.
	if !m.motionOn {
		return followTaps(m.update(msg))
	}
	// Each update works on its own copy of the animated values, so a model
	// kept from before the update is not moved by it.
	m.motion = m.motion.Clone()
	if tick, ok := msg.(anim.TickMsg); ok {
		return m.stepMotion(tick.At)
	}
	next, cmd := followTaps(m.update(msg))
	// A handler on *Model returns the pointer, so the settled model goes back
	// into it and the returned type stays the same.
	if p, ok := next.(*Model); ok {
		var nm Model
		nm, cmd = p.settleMotion(cmd)
		*p = nm
		return p, cmd
	}
	return next.(Model).settleMotion(cmd)
}

// update is the message switch. Update wraps it, so the motion targets are
// settled after every message, whichever branch handled it.
func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case modal.ToastTickMsg:
		// Drop the expired toasts; while any are left, re-arm the chain, or
		// the last one would stick.
		m.toasts = liveToasts(m.toasts, time.Now())
		if len(m.toasts) == 0 {
			m.toastTicking = false
			return m, nil
		}
		return m, modal.ToastTick(toastTickInterval)

	case spinner.TickMsg:
		// The frame advances. A tick that finds nothing spinning arms no next
		// one; followSpin starts the chain again when something does.
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		m.stepFrame++
		if !m.spinning() {
			m.spinTicking = false
			return m, nil
		}
		return m, cmd

	case autoRefreshTickMsg:
		m.autoRefreshTicking = false
		// Evaluate pause against the *current* model (lastKeyAt may have
		// advanced since the tick was scheduled).
		next := m.evaluateAutoRefresh(msg.at)
		if _, paused := next.(autoRefreshPausedMsg); paused {
			m.autoRefreshPaused = true
		} else {
			m.autoRefreshPaused = false
		}
		// The tick arms the next one, so the chain runs at one tick per
		// interval whatever the refresh does. Armed before m is returned:
		// the order of a call and a variable read in one return is unspecified.
		arm := m.armAutoRefresh()
		return m, tea.Batch(func() tea.Msg { return next }, arm)

	case autoRefreshPausedMsg:
		// Reschedule a full tick so pause can re-apply if the user is
		// still typing when the next interval elapses. The tick that sent
		// this message has usually armed the next one already.
		m.autoRefreshPaused = true
		arm := m.armAutoRefresh()
		return m, arm

	case SearchDoneMsg:
		// A search a newer one has superseded lands with nothing to show: the
		// newer search owns the rows, the error, the toast and the loading.
		if msg.gen != m.searchGen {
			return m, nil
		}
		p := m.panels[PanelSearch]
		p.loading = false
		p.loaded = true
		var toast, remark tea.Cmd
		if msg.Err != nil {
			p.err = msg.Err
			// A failed search is an error, not an empty result: say so in a toast.
			toast = m.setToast("Search: "+msg.Err.Error(), modal.ToastError)
		} else {
			p.items = msg.Results
			p.results = msg.Raw
			m.searchResults = msg.Raw
			// A write ended while the search ran: its marks may be older.
			if msg.marks != m.remarkGen {
				remark = m.remarkSearch()
			}
		}
		p.normalize()
		// The results are stored; the view moves to them only when the user
		// is still on Search. A search can take seconds, and landing must
		// not pull the user (or a dialog's panel) away (LB-47).
		var cmd tea.Cmd
		if m.activePanel == PanelSearch {
			cmd = m.switchPanel(PanelSearch)
		}
		return m, tea.Batch(cmd, toast, remark)

	case SearchMarksMsg:
		// A re-mark that is not the latest read the lists before a later write:
		// its marks may be stale, so they are read again (LB-20 b). The later
		// write may have ended without a refresh, so no other re-mark is sure.
		if msg.gen != m.remarkGen {
			again := m.remarkRows()
			return m, again
		}
		// Rows are matched by name, so marks read for an earlier search do not
		// land on the rows of a newer one.
		for i, r := range msg.Results {
			if i < len(m.searchResults) && m.searchResults[i].Name == r.Name {
				m.searchResults[i].Installed = r.Installed
			}
		}
		p := m.panels[PanelSearch]
		p.results = m.searchResults
		p.items = searchItems(m.searchResults)
		return m, nil

	case SearchInfoLoadedMsg:
		m.logOnlyReadLanded()
		if !m.searchInfoWanted(msg) {
			return m, nil
		}
		if msg.marks != m.remarkGen {
			// A write ended while brew read this: read it again.
			again := m.fetchSelectedSearchInfo()
			return m, again
		}
		m.searchInfo, m.searchInfoErr = nil, msg.Err
		m.searchInfoRow, _ = m.selectedSearchRow()
		if msg.Err == nil && msg.Content != "" {
			m.searchInfo, m.searchInfoErr = parseSearchInfo(msg.Content)
		}
		return m, nil

	case progress.FrameMsg:
		// A frame of the progress bar's own spring: the bar asks for the next
		// one until it is at rest.
		var cmd tea.Cmd
		m.opBar, cmd = m.opBar.Update(msg)
		return m, cmd

	case opAutoCloseMsg:
		// Only the operation the timer names, and only once it is done with no
		// batch still in flight. A newer or running operation is left alone.
		if m.opState != nil && m.opState == msg.op && m.opState.Done() && m.batchCount == 0 {
			m.opState = nil
		}
		return m, nil

	case TaskStartedMsg:
		title := msg.Title
		op := &Operation{
			Icon:      m.actionIcon(msg.ID),
			Status:    opRunning,
			Started:   time.Now(),
			TaskID:    msg.ID,
			TaskTitle: msg.Title,
		}
		// Surface the batch counter in the Operation overlay: batchCount
		// used to be write-only state with no user-visible effect (r3
		// finding R3-5). The title and the bar both carry it.
		if _, ok := m.batchIDs[msg.ID]; ok && m.batchTotal > 0 {
			title = fmt.Sprintf("%s (%d/%d done)", msg.Title, m.batchTotal-m.batchCount, m.batchTotal)
			op.BatchDone = m.batchTotal - m.batchCount
			op.BatchTotal = m.batchTotal
		}
		// Upgrade all is one brew run: its progress is the packages brew
		// has begun upgrading, out of the total in brew's own header.
		if msg.ID == "upgrade-all" {
			op.Upgrades = true
		}
		op.Title = title
		m.opState = op
		return m, m.tasks.RunNext()

	case UpdateTickMsg:
		m.updateTicking = false
		arm := m.armUpdateTicker()
		return m, arm

	case StartUpdateMsg:
		if m.isUpdating || m.cfg.Brew.UpdateOnStart == config.UpdateNever {
			return m, nil
		}
		// The launch read runs beside this update, so it may hold metadata the
		// update replaces: it is dropped if it lands after the update's refresh.
		m.launchStale = true
		// A refused update settles with no load after it, so the preload is
		// checked here too (updatePending), and the launch doctor starts here.
		cmd := m.beginUpdate()
		preload := m.preloadAfterCheck()
		doctor := m.launchDoctor()
		return m, tea.Batch(cmd, preload, doctor)

	case lastUpdateMsg:
		m.updateChecked = true
		if !m.updateIsStale(msg) {
			m.lastUpdate = msg.at
			cmd := m.preloadAfterCheck()
			doctor := m.launchDoctor()
			return m, tea.Batch(cmd, doctor)
		}
		m.launchStale = true
		if m.isUpdating {
			return m, nil
		}
		// As for StartUpdateMsg: a refused update has no load after it.
		cmd := m.beginUpdate()
		preload := m.preloadAfterCheck()
		doctor := m.launchDoctor()
		return m, tea.Batch(cmd, preload, doctor)

	case TaskOutputMsg:
		// Only the update's own lines: a queued update must not collect the
		// running task's output (FB6).
		if m.isUpdating && msg.ID == "brew-update" {
			m.updateOutput = append(m.updateOutput, msg.Lines...)
		}
		if m.opState != nil {
			for _, line := range msg.Lines {
				m.opState.AppendLine(line)
			}
		}
		return m, m.tasks.RunNext()

	case TaskCompletedMsg:
		if m.quitting {
			// The stop has ended: nothing runs after it, no refresh.
			return m, tea.Quit
		}
		if msg.ID == "brew-update" {
			m.isUpdating = false
			m.updateSettled = true
			// Only a finished update makes the metadata fresh (FB6).
			if msg.Err == nil {
				m.lastUpdate = time.Now()
			}
			m.opState = nil
			var toastTick tea.Cmd
			if errors.Is(msg.Err, context.Canceled) {
				toastTick = m.setToast("Update cancelled", modal.ToastInfo)
			} else if msg.Err != nil {
				toastTick = m.setToast("Update: "+msg.Err.Error(), modal.ToastError)
			} else {
				summary := parseUpdateSummary(m.updateOutput)
				if summary != "" {
					toastTick = m.setToast(summary, modal.ToastSuccess)
				}
			}
			// The update changed brew's metadata, so the outdated count is
			// read again here: it would be stale otherwise. Its refresh also
			// runs the one brew doctor of the launch.
			m.updateRefreshed = true
			m.writeEnded(msg.ID)
			cmds := []tea.Cmd{
				m.tasks.RunNext(),
				func() tea.Msg {
					return RefreshMsg{Task: msg.ID, LoadOutdated: true, ReloadDiagnostics: true}
				},
			}
			if toastTick != nil {
				cmds = append(cmds, toastTick)
			}
			return m, tea.Batch(cmds...)
		}
		if m.opState != nil {
			if msg.Err != nil {
				if errors.Is(msg.Err, context.Canceled) {
					m.opState.Status = opCancelled
				} else {
					m.opState.Status = opError
					m.opState.Err = msg.Err
				}
			} else {
				m.opState.Status = opSuccess
			}
			m.opState.Ended = time.Now()
		}
		// Batch bookkeeping applies to success, failure and cancel alike:
		// decrementing only on the success path left failed batch tasks
		// stuck in batchIDs with a permanently inflated batchCount, and a
		// later unrelated completion of the same ID could corrupt a future
		// batch's counter (r2 finding NEW-2).
		if n := m.batchIDs[msg.ID]; n > 0 {
			n--
			if n == 0 {
				delete(m.batchIDs, msg.ID)
			} else {
				m.batchIDs[msg.ID] = n
			}
			if m.batchCount > 0 {
				m.batchCount--
			}
			if m.batchCount == 0 {
				m.batchTotal = 0
			}
		}
		m.writeEnded(msg.ID)
		if msg.Err != nil && !errors.Is(msg.Err, context.Canceled) {
			c := m.setToast(failureText(msg.ID, msg.Title, msg.Err), modal.ToastError)
			return m, tea.Batch(
				c,
				m.tasks.RunNext(),
				serviceReload(msg.ID),
				tapsReload(msg.ID),
				m.packagesReload(msg.ID),
			)
		}
		if errors.Is(msg.Err, context.Canceled) {
			return m, tea.Batch(m.tasks.RunNext(), serviceReload(msg.ID), tapsReload(msg.ID), m.packagesReload(msg.ID))
		}
		return m.finishedMutation(msg.ID, msg.Title)

	case quitTimeoutMsg:
		return m, tea.Quit

	case SudoRunDoneMsg:
		return m.sudoRetryDone(msg)

	case MutationResultMsg:
		var move tea.Cmd
		if msg.Leaves != nil && m.activePanel == PanelFormulae {
			m.panels[PanelFormulae].toggleLeaves(msg.Leaves)
			// The filter can move the cursor to another row.
			if needsTabFetch(m.activePanel, m.activeTab) {
				move = m.moveTabContent()
			}
		}
		// A leaves read is no write: it leaves an open dialog alone, reloads
		// nothing, and toasts only a failure (FB13).
		if msg.Name == "leaves" {
			m.logOnlyReadLanded()
			var toast tea.Cmd
			if msg.Err != nil {
				toast = m.setToast(msg.Name+": "+msg.Err.Error(), modal.ToastError)
			}
			return m, tea.Batch(toast, move)
		}
		m.activeModal = nil
		var toast tea.Cmd
		switch {
		case msg.Err != nil:
			toast = m.setToast(msg.Name+": "+msg.Err.Error(), modal.ToastError)
		case msg.Leaves == nil:
			toast = m.setToast(msg.Name+" completed", modal.ToastSuccess)
		}
		return m, tea.Batch(toast, func() tea.Msg { return RefreshMsg{} })

	case DepCheckMsg:
		// The check answers only the dialog it was started for. A dialog
		// opened since, or one already answered, leaves the check with
		// nothing to resolve, so it is dropped (LB-47).
		pending, ok := m.activeModal.(*modal.ConfirmModal)
		if msg.gen != m.depCheckGen || !ok || !pending.Pending() {
			return m, nil
		}
		pending.Resolve(msg.Message, msg.Detail)
		return m, nil

	case VulnsMsg:
		if msg.Err != nil {
			m.vulns = vulnsState{status: vulnsFailed, err: msg.Err}
		} else {
			m.vulns = vulnsState{status: vulnsDone, report: msg.Report, stale: m.vulns.stale}
		}
		return m, nil

	case CleanupPreviewMsg:
		m.previews.landCleanup(msg)
		return m, nil

	case AutoremovePreviewMsg:
		m.previews.landUnused(msg)
		return m, nil

	case TabContentMsg:
		key := tabKey(msg.PanelID, msg.TabIndex, msg.ItemName)
		// Only the read in flight for the tab lands: one a refresh or a clear
		// superseded is dropped, and the map is left as it is.
		if m.tabFetching[key] != msg.gen {
			return m, nil
		}
		m.dropRowRead(key)
		if msg.PanelID == PanelStatus && msg.TabIndex == statusMissingTab {
			m.missing = missingRead{count: msg.Count, failed: msg.Err != nil}
		}
		if msg.Err != nil {
			m.tabContent[key] = "Error: " + msg.Err.Error()
		} else if msg.Content != "" {
			m.tabContent[key] = msg.Content
		} else {
			m.tabContent[key] = "No data"
		}
		return m, nil

	case tabSettledMsg:
		// The cursor rested on the row it reads now. A move or a tab change since
		// then moved the number on, and the old message does nothing.
		if msg.gen != m.tabSettle {
			return m, nil
		}
		cmd := m.loadTabContent()
		return m, cmd

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		clear(m.wrap.entries)
		m.terminalTooSmall = msg.Width < minTerminalWidth || msg.Height < minTerminalHeight
		m.ready = true
		// Re-derive the per-panel viewport heights once per resize, then
		// clamp cursor/offset per panel here in the Update loop instead
		// of during render (r1 finding 29, r3 finding R3-7).
		m.syncVisibleRows()
		for i := range m.panels {
			m.panels[i].height = m.height - 4
			m.panels[i].normalize()
		}
		return m, nil

	case DataLoadedMsg:
		// A launch read that lands after a stale update's refresh is issued holds
		// the data the update replaces. The refresh reads the panels again, so
		// that read is dropped. One that lands while the update runs, or after a
		// refused enqueue, is applied: it is the only data the panel has yet.
		if msg.launch && m.launchStale && m.updateRefreshed {
			return m, nil
		}
		cmd := m.landData(msg, false)
		if msg.PanelID != PanelStatus {
			m.absorbLanded(msg)
		}
		// The first Status load starts the preload. With update_on_start that
		// is the load after the brew update, so the preload reads fresh data.
		// In auto mode it waits for the launch check (updatePending).
		if msg.PanelID == PanelStatus && m.readCurrent(msg.PanelID, msg.gen) && m.cfg.GUI.Preload && !m.preload.started && !m.updatePending() {
			cmd = tea.Batch(cmd, tea.Batch(m.startPreload()...))
		}
		return m, cmd

	case doctorLoadedMsg:
		cmd := m.landDoctor(msg)
		return m, cmd

	case snapshotSavedMsg:
		cmd := m.savedMsgUpdate()
		return m, cmd

	case preloadedMsg:
		m.preload.inFlight--
		cmd := m.landData(DataLoadedMsg(msg), true)
		m.absorbLanded(DataLoadedMsg(msg))
		c := tea.Batch(cmd, tea.Batch(m.nextPreloadReads()...))
		return m, c

	case logsReadMsg:
		// A read for a view this model no longer has is stale, and it ends
		// the loop: nothing is applied and no next read is scheduled.
		if msg.gen != m.logs.gen {
			return m, nil
		}
		if !m.logsShown() {
			m.logs.started = false
			return m, nil
		}
		m.applyLogs(msg)
		return m, logsTick(msg.gen)

	case logsTickMsg:
		// The loop runs only while its view is on screen. A stale tick is
		// dropped: a newer view has its own loop.
		if msg.gen != m.logs.gen {
			return m, nil
		}
		if !m.logsShown() {
			m.logs.started = false
			return m, nil
		}
		c := m.readLogsCmd()
		return m, c

	case servicesReloadMsg:
		m.invalidatePanelCache(PanelServices)
		read := m.issueRead(PanelServices, fetchPanelData(m.client, PanelServices))
		return m, read

	case tapsReloadMsg:
		m.invalidatePanelCache(PanelTaps)
		read := m.issueRead(PanelTaps, fetchPanelData(m.client, PanelTaps))
		return m, read

	case RefreshMsg:
		m.clearTabContent()
		// M12 tiered refresh, narrowed to the panels the task can change
		// (taskPanels; "" is every panel):
		//   * Status always refreshes via fetchStatusData (never
		//     fetchPanelData — that default-case returns an empty stub).
		//     Its cache groups are those of the panels in scope.
		//   * The active panel refreshes when it is in scope (AC-04: R forces
		//     it even if TTL not expired — cache keys invalidated below).
		//   * Other loaded panels in scope refresh; unloaded stay lazy.
		// LoadOutdated is set by the R key and by the end of a brew update:
		// the status refresh below loads the outdated count only then.
		// Bust cache for force-refreshed classes so per-class TTLs do
		// not short-circuit the shell (AC-04).
		scope := taskPanels(msg.Task)
		// The panels read again: the active one when it is in scope, and the
		// in-scope ones that are loaded or whose first read is running.
		var reads []PanelID
		for _, p := range m.panels {
			if p.id == PanelStatus || p.id == PanelSearch || !slices.Contains(scope, p.id) {
				continue
			}
			// Saved rows with no read on its way are read too: they are on screen.
			if p.id == m.activePanel || p.loaded || m.firstReadRunning(p.id) || (p.saved() && !p.loading) {
				reads = append(reads, p.id)
			}
		}
		for _, id := range scope {
			// The outdated entries feed the dashboard's count from the cache, so
			// they are dropped only when their panel is read again (M9).
			if id == PanelOutdated && !slices.Contains(reads, id) {
				continue
			}
			m.invalidatePanelCache(id)
		}
		if msg.ReloadDiagnostics {
			m.invalidateCacheGroup("diagnostics")
		}

		// Doctor is its own read so the dashboard lands without it; it is one
		// of the refresh's reads, so the toast waits for it too.
		// While an update runs or waits its turn doctor is left out: the update's
		// own refresh runs it, and would throw this answer away.
		cmds := []tea.Cmd{
			m.issueRead(PanelStatus, refreshRead(fetchStatusData(m.client, msg.LoadOutdated))),
		}
		if !m.isUpdating {
			cmds = append(cmds, refreshRead(m.startDoctor()))
			m.doctorForced = msg.ReloadDiagnostics
		}
		for _, id := range reads {
			cmds = append(cmds, m.issueRead(id, refreshRead(fetchPanelData(m.client, id))))
		}
		// Count only the refresh's own reads so the "Data refreshed" toast fires
		// when the last of them lands; landData decrements for tagged landings
		// alone. A refresh that starts while an earlier one still has reads out
		// adds to the count: a reset would let the earlier reads' landings end it
		// while the new ones are pending.
		m.refreshQuiet = msg.Quiet && (m.refreshing == 0 || m.refreshQuiet)
		m.refreshing += len(cmds)
		// The Search marks come from the installed lists, which this refresh has
		// just invalidated: the re-mark starts now, so it shares their read.
		// The info pane is read again after a write only: R and an update keep it.
		if installedChanged(scope) {
			if msg.Task == "" || msg.Task == "brew-update" {
				cmds = append(cmds, m.remarkRows())
			} else {
				cmds = append(cmds, m.remarkSearch())
			}
		}
		return m, tea.Batch(cmds...)

	case tea.PasteMsg:
		// v1 delivered a paste as a KeyMsg, so it reached the active modal,
		// the focused search box, or started the search box from its panel.
		// v2 sends a PasteMsg instead; route it the same way.
		m.lastKeyAt = time.Now()
		m.autoRefreshPaused = false
		if m.activeModal != nil {
			updated, cmd := m.activeModal.Update(msg)
			next, ok := updated.(modal.Modal)
			if !ok {
				m.activeModal = nil
				return m, cmd
			}
			m.activeModal = next
			return m, cmd
		}
		if m.activePanel == PanelSearch && !m.searchInput.Focused() {
			m.searchInput.Focus()
		}
		if m.searchInput.Focused() {
			m.searchInput, cmd = m.searchInput.Update(msg)
		}
		return m, cmd

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case tea.KeyPressMsg:
		// M12 AC-03: every key press resets the auto-refresh pause
		// window so the next tick defers its work.
		m.lastKeyAt = time.Now()
		m.autoRefreshPaused = false
		return m.handleKey(msg)
	}

	if m.activeModal != nil {
		updated, cmd := m.activeModal.Update(msg)
		if modal, ok := updated.(modal.Modal); ok {
			m.activeModal = modal
		}
		return m, cmd
	}

	return m, nil
}

// View declares the terminal setup the program needs — the alternate screen
// and, when the GUI mouse option is on, cell-motion mouse reporting — and
// wraps the rendered screen. These used to be program options in main.go.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "lazybrew"
	// The app owns its canvas: the theme's base and text, as change-gate does.
	v.BackgroundColor = style.BgColor
	v.ForegroundColor = style.TextColor
	if m.cfg != nil && m.cfg.GUI.Mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

func (m Model) render() string {
	if !m.ready {
		return "Loading..."
	}

	if m.terminalTooSmall {
		warning := fmt.Sprintf("Terminal too small (%dx%d). Minimum: %dx%d",
			m.width, m.height, minTerminalWidth, minTerminalHeight)
		return lipgloss.NewStyle().
			Width(m.width).
			Height(m.height).
			Align(lipgloss.Center, lipgloss.Center).
			Render(style.ErrorBadge.Render(warning))
	}

	if m.showHelp {
		return m.renderHelpScreen()
	}

	l := m.screenLayout()
	sidebar := m.renderSidebar()
	mainContent := m.renderMainPanelIn(l)
	bottomBar := m.renderBottomBar()

	body := lipgloss.JoinHorizontal(lipgloss.Top, sidebar, mainContent)
	base := fitFrame(lipgloss.JoinVertical(lipgloss.Top, m.renderHeader(), body, bottomBar), m.width, m.height)

	// Overlays float over the finished frame, in stacking order: the toast
	// on the last body row, then the modal centred above it. Neither adds
	// a row, so the screen behind them keeps its size and position. While a
	// modal is open the frame behind it is muted first (dimBackdrop).
	var overlays []*lipgloss.Layer
	overlays = append(overlays, m.toastLayers()...)
	if m.activeModal != nil {
		base = dimBackdrop(base)
		overlays = append(overlays, centred(m.activeModal.View().Content, m.width, m.height, m.modalDropAt()))
	}
	if len(overlays) == 0 {
		return base
	}
	return compose(base, m.width, m.height, overlays...)
}

func sidebarWidth(cfg *config.Config, totalWidth int) int {
	pct := cfg.GUI.SidebarWidth
	if pct < 15 {
		pct = 15
	}
	if pct > 50 {
		pct = 50
	}
	w := totalWidth * pct / 100
	if w < 20 {
		w = 20
	}
	if w > 60 {
		w = 60
	}
	return w
}

// searchStyles draws the search input from the theme roles: the prompt and the
// cursor in the accent, typed text in the text role, the placeholder and
// suggestion muted. The bubbles defaults are a fixed palette, which the app's
// own canvas leaves unreadable on a light theme.
func searchStyles() textinput.Styles {
	focused := textinput.StyleState{
		Text:        style.TextStyle,
		Placeholder: style.MutedText,
		Suggestion:  style.MutedText,
		Prompt:      lipgloss.NewStyle().Foreground(style.AccentColor),
	}
	blurred := focused
	blurred.Text = style.SubtleText
	return textinput.Styles{
		Focused: focused,
		Blurred: blurred,
		Cursor:  textinput.CursorStyle{Color: style.AccentColor, Shape: tea.CursorBlock, Blink: true},
	}
}
