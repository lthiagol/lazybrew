package gui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/config"
	"lazybrew/internal/gui/modal"
)

// handleKey answers a key press. The open modal takes it first; otherwise the
// search box, the help screen and the panel's keys do, and a key typed on the
// Search panel goes to the search box.
func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	// ctrl+c ends a quit at once: from its dialog, or while it stops brew.
	// While stopping, no other key starts anything.
	if msg.String() == "ctrl+c" && (m.quitting || m.activeModal != nil && m.pendingAction == "quit") {
		m.tasks.CancelAll()
		return m, tea.Quit
	}
	if m.quitting {
		return m, nil
	}

	if m.activeModal != nil {
		updated, cmd := m.activeModal.Update(msg)
		next, ok := updated.(modal.Modal)
		if !ok {
			// Not a modal any more, so there is no result to act on.
			m.activeModal = nil
			return m, cmd
		}
		m.activeModal = next
		if next.Done() || next.Cancelled() {
			result := next.Result()
			m.activeModal = nil
			return m.handleModalResult(result, cmd)
		}
		return m, cmd
	}

	if m.searchInput.Focused() {
		switch msg.String() {
		case "tab":
			// Tab moves on even while the box has focus; switchPanel blurs it.
			c := m.nextPanel()
			return m, c
		case "shift+tab":
			c := m.prevPanel()
			return m, c
		case "esc":
			m.searchInput.Blur()
			return m, nil
		case "enter":
			q := strings.TrimSpace(m.searchInput.Value())
			if q != "" {
				m.searchInput.Blur()
				c := m.executeSearch(q)
				return m, c
			}
			return m, nil
		case "q", "ctrl+c":
			if m.searchInput.Value() == "" {
				return m.requestQuit()
			}
			m.searchInput, cmd = m.searchInput.Update(msg)
			return m, cmd
		case "/":
			// On an empty box, / only keeps it focused. `7` then `/` from
			// Formulae or Casks lands here and must not type a slash.
			if m.searchInput.Value() == "" {
				return m, nil
			}
			m.searchInput, cmd = m.searchInput.Update(msg)
			return m, cmd
		default:
			m.searchInput, cmd = m.searchInput.Update(msg)
			return m, cmd
		}
	}

	if m.filterInput.Focused() {
		return m.filterKey(msg)
	}

	// While help is open its own keys scroll it or close it; the rest
	// pass through as they always have.
	if m.showHelp {
		if next, handled := m.helpKey(msg.String()); handled {
			return next, nil
		}
	}

	if toast, held := m.holdKey(msg.String()); held {
		return m, toast
	}

	switch msg.String() {
	case "q", "ctrl+c":
		return m.requestQuit()
	case "esc":
		// A brew update leaves the panels in use, so Esc closes what is open there
		// before it stops the update. (helpKey has closed help by now.)
		if m.opState != nil && m.opState.Running() && (m.opCovers() || m.panels[m.activePanel].query == "") {
			m.tasks.CancelCurrent()
			m.opState.Cancelling = true
			return m, nil
		}
		if m.opState != nil && m.opState.Done() {
			m.opState = nil
			return m, nil
		}
		if m.showHelp {
			m.showHelp = false
		}
		if m.panels[m.activePanel].query != "" {
			m.clearFilter()
		}
		return m, nil
	case "R":
		if m.cfg.Brew.UpdateOnStart != config.UpdateNever && !m.isUpdating {
			// The update task and the load-flagged refresh travel
			// together: R is an explicit user request, so the
			// outdated count must be loaded even when R also runs
			// `brew update`. The completion of the update loads it
			// again once the metadata has changed. Under auto R
			// updates too: it is the user asking, not the launch check.
			update := m.beginUpdate()
			return m, tea.Batch(
				update,
				func() tea.Msg { return RefreshMsg{LoadOutdated: true, ReloadDiagnostics: true} },
			)
		}
		// R is the only path allowed to shell out to `brew outdated`:
		// the dashboard's outdated count is loaded on demand.
		return m, func() tea.Msg { return RefreshMsg{LoadOutdated: true, ReloadDiagnostics: true} }

	case "C":
		m.logCollapsed = !m.logCollapsed
		// The toggle changes the main list height (logLayoutHeights)
		// without a resize, so re-clamp the active panel's
		// cursor/offset against the new effective viewport — the
		// smaller of the sidebar and main-list windows, which the
		// shared offset must satisfy (r3 finding R3-4).
		vc := m.panels[m.activePanel].visibleCount()
		mainH := m.screenLayout().contentH
		m.panels[m.activePanel].normalizeToHeight(min(vc, mainH))
		return m, nil

	case "tab":
		cmd := m.nextPanel()
		return m, cmd
	case "shift+tab":
		cmd := m.prevPanel()
		return m, cmd
	case "1", "2", "3", "4", "5", "6", "7":
		// The digits follow the panel order: 1 is the first panel.
		cmd := m.switchPanel(PanelID(msg.String()[0] - '1'))
		return m, cmd

	case "j", "down":
		m.panels[m.activePanel].down()
		if needsTabFetch(m.activePanel, m.activeTab) {
			c := m.moveTabContent()
			return m, c
		}
		return m, nil
	case "k", "up":
		m.panels[m.activePanel].up()
		if needsTabFetch(m.activePanel, m.activeTab) {
			c := m.moveTabContent()
			return m, c
		}
		return m, nil

	case "home":
		return m.scrollContentTo(0), nil
	case "end":
		return m.scrollContentTo(m.contentLast()), nil
	case "g", "G":
		// On Search these letters are typed into the search box, as before.
		// Elsewhere they are the top and bottom keys.
		if m.activePanel != PanelSearch {
			if msg.String() == "g" {
				return m.scrollContentTo(0), nil
			}
			return m.scrollContentTo(m.contentLast()), nil
		}

	case "h":
		// Search has no tabs, and h types into its box, so it falls through.
		if m.activePanel != PanelSearch {
			c := m.prevTab()
			return m, c
		}
	case "left":
		c := m.prevTab()
		return m, c
	case "l":
		if m.activePanel != PanelSearch {
			c := m.nextTab()
			return m, c
		}
	case "right":
		c := m.nextTab()
		return m, c

	case "/":
		if m.panels[m.activePanel].canFilter() {
			c := m.openFilter()
			return m, c
		}
		m.switchPanel(PanelSearch)
		cmd := m.searchInput.Focus()
		return m, cmd

	case "enter":
		if needs, ok := m.terminalRetry(); ok {
			return m.retryInTerminal(needs)
		}
		if m.activePanel == PanelSearch && len(m.searchResults) > 0 {
			c := m.fetchSelectedSearchInfo()
			return m, c
		}
		if m.activePanel == PanelStatus && !m.showHelp && !m.opCovers() {
			if t, ok := m.statusRowTarget(); ok {
				return m.openTarget(t)
			}
		}

	case "y":
		// On Search the letter is typed into the box, as g and h are, unless
		// an Operation covers it: the overlay owns the keys then. Help hides the
		// panel, so nothing is copied while it is open.
		if !m.showHelp && (m.opCovers() || m.activePanel != PanelSearch) {
			return m.copyScreen()
		}

	case "?":
		m.showHelp = !m.showHelp
		m.helpScroll = 0
		return m, nil

	case "i":
		if m.activePanel == PanelSearch {
			if r, ok := m.selectedSearchRow(); ok && r.Installed {
				return m.alreadyInstalled(r.Name)
			}
			return m.confirmMutation(mutInstall, "Install")
		}
		// Formulae and Casks list installed packages only, so an install starts on
		// Search. Here i says the row is installed, as Search does.
		if m.activePanel == PanelFormulae || m.activePanel == PanelCasks {
			if name := m.panels[m.activePanel].selectedName(); name != "" {
				return m.alreadyInstalled(name)
			}
		}
	case "x":
		if m.activePanel == PanelFormulae || m.activePanel == PanelCasks || m.activePanel == PanelSearch {
			return m.confirmUninstall(mutUninstall)
		}
		if m.activePanel == PanelTaps {
			return m.confirmUntap()
		}
	case "X":
		if m.activePanel == PanelCasks || m.activePanel == PanelSearch {
			return m.confirmUninstall(mutZap)
		}
	case "r":
		if m.activePanel == PanelFormulae || m.activePanel == PanelCasks {
			return m.confirmMutation(mutReinstall, "Reinstall")
		}
		if m.activePanel == PanelTaps {
			return m.confirmRepair()
		}
		if m.activePanel == PanelServices {
			return m.serviceAction("restart")
		}
	case "F":
		if m.activePanel == PanelSearch || m.activePanel == PanelFormulae || m.activePanel == PanelCasks {
			if tg, ok := m.selectedTarget(mutFetch, "Fetch"); ok {
				return m.doMutation(tg)
			}
		}
	case "u":
		if m.activePanel == PanelOutdated {
			if len(m.batch.selected) > 0 {
				return m.confirmBatchUpgrade()
			}
			return m.confirmMutation(mutUpgrade, "Upgrade")
		}
		if m.activePanel == PanelFormulae || m.activePanel == PanelCasks {
			return m.confirmMutation(mutUpgrade, "Upgrade")
		}
	case "U":
		// Upgrade-all only from package panels: pressing U on
		// Services/Taps/Search silently queued a global formula
		// upgrade from an unrelated panel (r1 finding 25).
		if m.activePanel == PanelFormulae || m.activePanel == PanelCasks || m.activePanel == PanelOutdated {
			return m.confirmMutation(mutUpgradeAll, "Upgrade All")
		}
	case "space":
		if m.activePanel == PanelOutdated {
			// An empty or unloaded list has no row to select (LB-47).
			if p := m.panels[PanelOutdated]; p.selected >= 0 && p.selected < len(p.items) {
				if k, ok := p.batchKeyAt(p.selected); ok {
					m.batch.toggle(k)
				}
			}
		}
	case "a":
		if m.activePanel == PanelTaps {
			m, cmd := m.startTapAdd()
			return m, cmd
		}
		if m.activePanel == PanelOutdated {
			// Acts on the rows shown: when all of them are selected, deselects them;
			// otherwise selects them all. Packages not shown keep their state.
			p := m.panels[PanelOutdated]
			var keys []batchKey
			for i := range p.items {
				if k, ok := p.batchKeyAt(i); ok {
					keys = append(keys, k)
				}
			}
			allSelected := len(keys) > 0
			for _, k := range keys {
				if !m.batch.selected[k] {
					allSelected = false
					break
				}
			}
			for _, k := range keys {
				if allSelected {
					delete(m.batch.selected, k)
				} else {
					m.batch.selected[k] = true
				}
			}
			return m, nil
		}
	case "t":
		if m.activePanel == PanelTaps {
			m, cmd := m.toggleTrust()
			return m, cmd
		}
	case "T":
		if m.activePanel == PanelTaps {
			m, cmd := m.startTrustMenu()
			return m, cmd
		}
	case "s":
		if m.activePanel == PanelServices {
			return m.serviceAction("start")
		}
	case "S":
		if m.activePanel == PanelServices {
			return m.serviceAction("stop")
		}
	case "f":
		if m.activePanel == PanelServices {
			return m.serviceAction("run")
		}
	case "e":
		if m.activePanel == PanelServices && m.activeTab == servicesLogsTab {
			m.toggleLogStream()
			return m, nil
		}
	case "c":
		if m.activePanel == PanelServices {
			return m.serviceCleanup()
		}
		if m.activePanel == PanelStatus {
			return m.previewKey(statusCleanupTab)
		}
	case "d":
		if m.activePanel == PanelStatus {
			return m.openDoctorTab()
		}
	case "L":
		if m.activePanel == PanelFormulae {
			return m.toggleLeaves()
		}
	case "A":
		if m.activePanel == PanelStatus {
			return m.previewKey(statusUnusedTab)
		}
	case "B":
		if m.activePanel == PanelStatus {
			return m.brewfileMenu()
		}
	case "v":
		if m.activePanel == PanelStatus {
			return m.checkVulns()
		}
	case "m":
		if m.activePanel == PanelStatus {
			return m.openDiagnosticsTab(statusMissingTab)
		}
	case "p":
		// Pin is formula-only: `brew pin` has no cask counterpart, and
		// the old cask path read the pinned flag from a misindexed
		// cask (r1 finding 13).
		if m.activePanel == PanelFormulae {
			return m.togglePin()
		}
	}

	if m.activePanel == PanelSearch && !m.searchInput.Focused() {
		if msg.Text != "" && msg.Code != tea.KeySpace {
			m.searchInput.Focus()
			m.searchInput, cmd = m.searchInput.Update(msg)
			return m, cmd
		}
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

// alreadyInstalled is the toast for i on a row whose package is installed: x
// removes it. Search and the installed lists give the same answer.
func (m Model) alreadyInstalled(name string) (tea.Model, tea.Cmd) {
	c := m.setToast(name+" is already installed, x to uninstall", modal.ToastInfo)
	return m, c
}
