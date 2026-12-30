package gui

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/modal"
	"lazybrew/internal/gui/style"
	"lazybrew/internal/snapshot"
)

// Snapshotter is the launch snapshot: what the last session saved, and the
// save of this session's good reads. *snapshot.Store is one.
type Snapshotter interface {
	Load() snapshot.Data
	Save(snapshot.Data) error
}

// snapshotPanels are the panels a snapshot keeps, in the order they are seeded.
var snapshotPanels = []PanelID{PanelFormulae, PanelCasks, PanelOutdated, PanelTaps}

// snapshotSavedMsg ends a save of the snapshot. A save asked for meanwhile
// runs then (saveSnapshot).
type snapshotSavedMsg struct{}

// UseSnapshot loads s once and seeds each panel it has a part for with that
// part's rows and its age, and the Status panel with their counts. A seeded panel
// shows them until its live read lands, and it is read when it is opened. Each
// good live landing is saved back to s.
func (m *Model) UseSnapshot(s Snapshotter) {
	m.snap = s
	m.snapData = s.Load()
	// Init has the dashboard's read under way, with rows saved or none.
	status := m.panels[PanelStatus]
	status.loading = true
	for _, id := range snapshotPanels {
		msg, at := savedRows(m.snapData, id)
		if at.IsZero() {
			continue
		}
		p := m.panels[id]
		p.items = msg.Items
		p.formulae = msg.Formulae
		p.casks = msg.Casks
		p.taps = msg.Taps
		p.trustUnknown = msg.TrustUnknown
		p.trusted = msg.Trusted
		if id == PanelTaps {
			p.setTapRows()
		}
		p.indexInstalled()
		p.normalize()
		p.asOf = at
		// The dashboard is as old as the oldest count it shows.
		if !status.saved() || at.Before(status.asOf) {
			status.asOf = at
		}
	}
	m.syncStatusRows()
}

// syncStatusRows draws the Status box's rows again from the counts the dashboard
// shows. Before the first read, with nothing saved, there are none.
func (m *Model) syncStatusRows() {
	p := m.panels[PanelStatus]
	switch {
	case p.saved():
		p.items = statusRows(m.dashboardStatus())
	case p.loaded:
		p.items = statusRows(m.status)
	default:
		return
	}
	p.normalize()
}

// savedRows is the rows of panel id's part in d, built as fetchPanelData builds
// a read's. Its slices are copies: the panels never share them with d. at is
// zero when the part was never read.
func savedRows(d snapshot.Data, id PanelID) (DataLoadedMsg, time.Time) {
	switch id {
	case PanelFormulae:
		f := slices.Clone(d.Formulae.Value)
		return DataLoadedMsg{PanelID: id, Items: formulaRowNames(f), Formulae: f}, d.Formulae.At
	case PanelCasks:
		c := slices.Clone(d.Casks.Value)
		return DataLoadedMsg{PanelID: id, Items: caskRowNames(c), Casks: c}, d.Casks.At
	case PanelOutdated:
		f := slices.Clone(d.Outdated.Value.Formulae)
		c := slices.Clone(d.Outdated.Value.Casks)
		return DataLoadedMsg{PanelID: id, Items: outdatedRowNames(f, c), Formulae: f, Casks: c}, d.Outdated.At
	case PanelTaps:
		t := d.Taps.Value
		return DataLoadedMsg{
			PanelID:      id,
			Taps:         slices.Clone(t.Taps),
			TrustUnknown: t.TrustUnknown,
			Trusted:      slices.Clone(t.Trusted),
		}, d.Taps.At
	}
	return DataLoadedMsg{PanelID: id}, time.Time{}
}

// keepSnapshot puts a good, current landing into the snapshot data and starts
// its save. A failed read is not kept, nor a Taps read whose trust state is
// unknown or failed. The full list is kept, whatever a filter narrows the rows
// to. A stale landing never gets here (landData returns first).
func (m *Model) keepSnapshot(msg DataLoadedMsg) tea.Cmd {
	if m.snap == nil || msg.Err != nil {
		return nil
	}
	// The time is the landing's. A landing served from brew.Cache was read a
	// little earlier, by up to the list's TTL when its panel is first opened late
	// with the preload off.
	now := time.Now()
	switch msg.PanelID {
	case PanelFormulae:
		m.snapData.Formulae = snapshot.Part[[]brew.Formula]{At: now, Value: slices.Clone(msg.Formulae)}
	case PanelCasks:
		m.snapData.Casks = snapshot.Part[[]brew.Cask]{At: now, Value: slices.Clone(msg.Casks)}
	case PanelOutdated:
		m.snapData.Outdated = snapshot.Part[snapshot.Outdated]{At: now, Value: snapshot.Outdated{
			Formulae: slices.Clone(msg.Formulae),
			Casks:    slices.Clone(msg.Casks),
		}}
	case PanelTaps:
		if msg.TrustUnknown || msg.TrustErr != nil {
			return nil
		}
		m.snapData.Taps = snapshot.Part[snapshot.Taps]{At: now, Value: snapshot.Taps{
			Taps:    slices.Clone(msg.Taps),
			Trusted: slices.Clone(msg.Trusted),
		}}
	default:
		return nil
	}
	return m.saveSnapshot()
}

// saveSnapshot starts a save of the snapshot data off the UI loop. While a save
// runs, a save asked for is held: the running one's end starts it with the data
// then held, so the last data wins and no two saves overlap.
func (m *Model) saveSnapshot() tea.Cmd {
	if m.snapSaving {
		m.snapDirty = true
		return nil
	}
	m.snapSaving = true
	s, d := m.snap, m.snapData
	return func() tea.Msg {
		// A failed save costs nothing: the next launch shows the one before.
		_ = s.Save(d)
		return snapshotSavedMsg{}
	}
}

// savedMsgUpdate is the snapshotSavedMsg handler: the next save, when one was
// held while this one ran.
func (m *Model) savedMsgUpdate() tea.Cmd {
	m.snapSaving = false
	if !m.snapDirty {
		return nil
	}
	m.snapDirty = false
	return m.saveSnapshot()
}

// saved is whether the panel shows rows from a saved read, not this session's.
// Its live read has not landed, or has failed.
func (p *panelData) saved() bool {
	return !p.asOf.IsZero()
}

// live is whether the panel shows rows read in this session. What another view
// takes from the panel's rows, with no age beside it, asks this first.
func (p *panelData) live() bool {
	return p.loaded && !p.saved()
}

// liveFormulae is the full Formulae list, for a view that is not that panel; nil
// while the rows are saved ones.
func (m Model) liveFormulae() []brew.Formula {
	if p := m.panels[PanelFormulae]; !p.saved() {
		return p.fullFormulae()
	}
	return nil
}

// liveCasks is liveFormulae for the Casks list.
func (m Model) liveCasks() []brew.Cask {
	if p := m.panels[PanelCasks]; !p.saved() {
		return p.fullCasks()
	}
	return nil
}

// savedLine says what is happening to the saved rows a panel or the dashboard
// shows: the update under way, else their age, after the failure if the update
// failed. It is one line, cut by the caller.
func (m Model) savedLine(at time.Time, updating bool, err error) string {
	shown := "Showing data from " + agoText(time.Since(at))
	switch {
	case updating:
		return m.busyText("Updating")
	case err != nil:
		reason := strings.Join(strings.Fields(err.Error()), " ")
		// The reason comes last: it is the part a narrow terminal can lose.
		return style.ErrorText.Render("Update failed, R to retry. ") +
			style.SubtleText.Render(shown+". "+reason)
	}
	return style.SubtleText.Render(shown)
}

// savedLabel is the box label of a saved panel no read is under way for: its age,
// with the error badge when the last read failed.
func savedLabel(p *panelData) borderLabel {
	age := agoText(time.Since(p.asOf))
	// Every form keeps the age: a narrow box shows it nowhere else. Where the
	// failure badge does not fit either, the age itself is red.
	short := strings.TrimSuffix(age, " ago")
	least := style.SubtleText.Render(short)
	if p.err != nil {
		badge := style.ErrorBadge.Render("!")
		return borderLabel{full: badge + style.SubtleText.Render(" "+age), short: badge + style.SubtleText.Render(short), least: style.ErrorText.Render(short)}
	}
	return borderLabel{full: style.SubtleText.Render(age), short: least}
}

// panelHead is the line above a saved panel's content; "" for a panel that
// shows this session's rows. The Status panel's other tabs are read live, so its
// dashboard draws the line itself. An open operation covers the rows, and the
// line would read as its own.
func (m Model) panelHead() string {
	p := m.panels[m.activePanel]
	if !p.saved() || p.id == PanelStatus || m.opCovers() {
		return ""
	}
	return m.savedLine(p.asOf, m.updating(p), p.err)
}

// dashboardStatus is the status a saved dashboard draws: the live summary, with
// each count it does not know yet taken from the saved part that counts it.
func (m Model) dashboardStatus() statusSummary {
	var saved statusSummary
	for _, id := range snapshotPanels {
		if msg, at := savedRows(m.snapData, id); !at.IsZero() {
			saved.absorbPanel(id, msg)
		}
	}
	s := m.status
	s.fillUnknown(saved)
	return s
}

// heldKeys are the keys that write to brew, or select rows for a write, on each
// panel a snapshot can fill. They act on what a row says (its name, its kind,
// whether it is pinned or trusted), so on saved rows they wait for the live read.
// Adding a tap names no row, so it is not held.
var heldKeys = map[PanelID][]string{
	PanelFormulae: {"i", "x", "r", "F", "u", "U", "p"},
	PanelCasks:    {"i", "x", "X", "r", "F", "u", "U"},
	PanelOutdated: {"u", "U", "space", "a"},
	PanelTaps:     {"x", "r", "t", "T"},
}

// holdKey answers a held key on a saved panel with a toast that says when it
// will work. It reports whether the key was held.
func (m *Model) holdKey(key string) (tea.Cmd, bool) {
	p := m.panels[m.activePanel]
	if !p.saved() || !slices.Contains(heldKeys[m.activePanel], key) {
		return nil, false
	}
	text := "This list is from " + agoText(time.Since(p.asOf))
	if m.updating(p) {
		text += ". Try again when it has updated"
	} else {
		text += ". Press R to update it first"
	}
	return m.setToast(text, modal.ToastInfo), true
}
