package gui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/modal"
)

// landData applies a panel's fresh data to the model and returns the commands
// the landing starts. preloaded is set for a preload read.
func (m *Model) landData(msg DataLoadedMsg, preloaded bool) tea.Cmd {
	// A stale read changes nothing on its panel. A refresh read still counts
	// down its refresh; a preload read's slot is freed by the caller.
	if !m.readCurrent(msg.PanelID, msg.gen) {
		if !preloaded {
			return m.countRefreshLanding(msg.refresh)
		}
		return nil
	}
	if int(msg.PanelID) < len(m.panels) {
		p := m.panels[msg.PanelID]
		// A reload keeps the cursor on the same row, by its name and kind: the
		// same package (LB-47), service (AC-03.3), or tap or trusted item
		// (v2-10 AC-04.1, lb30 AC-02).
		name, kind := p.selectedName(), p.selectedKind()
		p.loading = false
		p.loaded = true
		p.err = msg.Err
		if msg.Err == nil {
			// The rows are this session's now: the saved ones and their age go.
			p.asOf = time.Time{}
			// The Taps rows come from the taps and trusted entries, below. Any
			// other list with a filter on it is applied again to the fresh rows,
			// with the cursor kept on the same row (lb26).
			switch {
			case msg.PanelID == PanelTaps:
			case p.narrowed():
				p.unfilteredItems = msg.Items
				p.unfilteredFormulae = msg.Formulae
				p.unfilteredCasks = msg.Casks
				p.unfilteredServices = msg.Services
				p.narrow(name, kind)
			default:
				p.items = msg.Items
				p.formulae = msg.Formulae
				p.casks = msg.Casks
				p.services = msg.Services
				p.selectRow(name, kind)
			}
			p.taps = msg.Taps
			p.trustUnknown = msg.TrustUnknown
			p.trusted = msg.Trusted
			if msg.PanelID == PanelTaps {
				// The Taps rows, and their names, come from the taps and trusted
				// entries, not from msg.Items.
				p.setTapRows()
				p.selectRow(name, kind)
			}
			p.serviceInfo = msg.ServiceInfo
			p.serviceInfoErr = msg.ServiceInfoErr
			if msg.PanelID == PanelStatus {
				// Doctor lands on its own (landDoctor): the dashboard
				// keeps the result it already has.
				doctor, doctorErr := m.status.Doctor, m.status.DoctorErr
				m.status = msg.Summary
				m.status.Doctor, m.status.DoctorErr = doctor, doctorErr
				m.status.fillUnknown(m.landed)
				p.items = statusRows(m.status)
			}
			selectNamed(p, p.services, func(s brew.Service) string { return s.Name }, name)
		}
		p.indexInstalled()
		p.normalize()
	}
	// The Outdated panel was just rewritten: an index-based batch
	// selection would silently remap onto different rows and make a
	// later batch upgrade target the wrong packages (r4 finding
	// R4-2). A failed fetch keeps the old items, so the selection is
	// only dropped when the list actually changed.
	if msg.PanelID == PanelOutdated && msg.Err == nil {
		m.batch.selected = make(map[batchKey]bool)
	}
	// A failed trust read is toasted once: a refresh that fails the same way
	// stays quiet, and the trusted rows are simply absent (lb30 AC-02).
	var trustToast tea.Cmd
	if msg.PanelID == PanelTaps && msg.Err == nil {
		p := m.panels[PanelTaps]
		if msg.TrustErr != nil && !p.trustFailed {
			trustToast = m.setToast("Could not read the trust list: "+msg.TrustErr.Error(), modal.ToastError)
		}
		p.trustFailed = msg.TrustErr != nil
	}
	m.clearPanelTabContent(msg.PanelID)
	keep := m.keepSnapshot(msg)
	// Only the refresh's own reads count: a preload, lazy-load, launch or
	// reload read is not one a refresh waits for.
	if !preloaded {
		if done := m.countRefreshLanding(msg.refresh); done != nil {
			return tea.Batch(trustToast, done, keep)
		}
	}
	// The active panel's own landing reads its tab at once, so a slow read
	// (brew doctor) does not hold it back; the refresh's end then skips a
	// tab already read or in flight (tabFetching).
	if msg.PanelID == m.activePanel && needsTabFetch(m.activePanel, m.activeTab) {
		return tea.Batch(trustToast, m.loadTabContent(), keep)
	}
	return tea.Batch(trustToast, keep)
}

// countRefreshLanding counts down the refresh for one of its own reads
// (refresh set). When that was the last one, it returns the "Data refreshed"
// toast and the tab reload; otherwise nil.
func (m *Model) countRefreshLanding(refresh bool) tea.Cmd {
	if m.refreshing == 0 || !refresh {
		return nil
	}
	m.refreshing--
	if m.refreshing > 0 {
		return nil
	}
	if m.refreshQuiet {
		m.refreshQuiet = false
		return m.loadTabContent()
	}
	return tea.Batch(
		m.setToast("Data refreshed", modal.ToastSuccess),
		m.loadTabContent(),
	)
}

// landDoctor applies a brew doctor read to the Health card. A read older than
// the latest issued (doctorGen) is not applied, nor a launch read that lands
// after a stale update's refresh; a refresh read still counts the refresh down.
func (m *Model) landDoctor(msg doctorLoadedMsg) tea.Cmd {
	cmd := m.countRefreshLanding(msg.refresh)
	if msg.gen != m.doctorGen || (msg.launch && m.launchStale && m.updateRefreshed) {
		return cmd
	}
	m.doctorPending = false
	m.doctorLast = &doctorRun{warnings: msg.warnings, err: msg.err}
	if msg.err != nil {
		m.status.Doctor = knownCount{}
		m.status.DoctorErr = msg.err.Error()
		return cmd
	}
	m.status.Doctor = knownCount{N: len(msg.warnings), Known: true}
	m.status.DoctorErr = ""
	return cmd
}
