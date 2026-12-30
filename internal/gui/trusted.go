package gui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/presentation"
	"lazybrew/internal/gui/style"
)

// trustedItemTabs is the tab bar of a trusted item on the Taps list: its Info
// tab alone. The tab's index is tapInfoTab, the first of the Taps tabs.
var trustedItemTabs = []tabInfo{{"Info", tapInfoTab}}

// trustedRows is every trusted formula, cask and command, in kind order and
// alphabetical within each kind. tapRows places them under their taps. A tap is
// not in this list.
func trustedRows(entries []brew.TrustEntry) []brew.TrustEntry {
	rows := make([]brew.TrustEntry, 0, len(entries))
	for _, kind := range []brew.TrustType{brew.TrustTypeFormula, brew.TrustTypeCask, brew.TrustTypeCommand} {
		start := len(rows)
		for _, e := range entries {
			if e.Type == kind {
				rows = append(rows, e)
			}
		}
		slices.SortFunc(rows[start:], func(a, b brew.TrustEntry) int {
			return strings.Compare(a.Name, b.Name)
		})
	}
	return rows
}

// tapRow is one row of the Taps list: a tap, or a trusted item. tap and item are
// indexes into the panel's taps and trusted; the one that does not apply is -1.
// under is set on an item that sits under its tap.
type tapRow struct {
	tap, item int
	under     bool
}

// tapRows is the Taps list in display order: the taps alphabetical, each followed
// by its trusted items indented under it, then the trusted items whose tap is not
// on the list, unindented. trusted must be in trustedRows order, so the items under
// a tap keep kind order, then name.
func tapRows(taps []brew.Tap, trusted []brew.TrustEntry) []tapRow {
	order := make([]int, len(taps))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return strings.Compare(taps[a].Name, taps[b].Name)
	})
	rows := make([]tapRow, 0, len(taps)+len(trusted))
	listed := make(map[string]bool, len(taps))
	for _, i := range order {
		listed[taps[i].Name] = true
		rows = append(rows, tapRow{tap: i, item: -1})
		for j, e := range trusted {
			if e.Tap == taps[i].Name {
				rows = append(rows, tapRow{tap: -1, item: j, under: true})
			}
		}
	}
	for j, e := range trusted {
		if !listed[e.Tap] {
			rows = append(rows, tapRow{tap: -1, item: j})
		}
	}
	return rows
}

// setTapRows builds the Taps list from taps and trusted: the typed rows and the
// names the cursor and the filters read. A query narrows the full rows, which are
// kept for it. Every Taps lookup goes through tapRowAt, so no index walks taps or
// trusted directly.
func (p *panelData) setTapRows() {
	full := tapRows(p.taps, p.trusted)
	p.tapRows = full
	p.items = p.tapRowNames(full)
	if p.narrowed() {
		p.unfilteredTapRows = full
		p.unfilteredItems = p.items
		p.narrowTaps()
	}
}

// tapRowName is the name of a Taps row: its tap, or its trusted item.
func (p *panelData) tapRowName(r tapRow) string {
	if r.tap >= 0 {
		return p.taps[r.tap].Name
	}
	return p.trusted[r.item].Name
}

// tapRowNames is the name of each row, in order.
func (p *panelData) tapRowNames(rows []tapRow) []string {
	names := make([]string, len(rows))
	for i, r := range rows {
		names[i] = p.tapRowName(r)
	}
	return names
}

// filterTapRows keeps the rows the query matches. A tap is kept too when one of
// its trusted items matches, so an item never loses its tap.
func (p *panelData) filterTapRows(full []tapRow) []tapRow {
	keep := make([]bool, len(full))
	for i, r := range full {
		if !p.queryMatches(p.tapRowName(r)) {
			continue
		}
		keep[i] = true
		if r.under {
			// Its tap is the nearest tap row above it: items sit right under their tap.
			j := i - 1
			for j >= 0 && full[j].tap < 0 {
				j--
			}
			if j >= 0 {
				keep[j] = true
			}
		}
	}
	rows := make([]tapRow, 0, len(full))
	for i, r := range full {
		if keep[i] {
			rows = append(rows, r)
		}
	}
	return rows
}

// tapRowAt is the Taps row at index i, false when there is none.
func (p *panelData) tapRowAt(i int) (tapRow, bool) {
	if i < 0 || i >= len(p.tapRows) {
		return tapRow{}, false
	}
	return p.tapRows[i], true
}

// followTaps brings the Taps tab bar in step with the cursor once an update is
// done: a trusted item has the Info tab alone. It runs before the motion settles,
// so the tab underline aims at the bar that is drawn.
func followTaps(next tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	switch nm := next.(type) {
	case *Model:
		nm.syncTapTabs()
	case Model:
		nm.syncTapTabs()
		return nm, cmd
	}
	return next, cmd
}

// syncTapTabs sets the tab bar to the Taps tabs, or to the Info tab alone when the
// cursor is on a trusted item. A tab index the shorter bar no longer has goes to Info.
func (m *Model) syncTapTabs() {
	if m.activePanel != PanelTaps {
		return
	}
	m.tabs = panelTabs[PanelTaps]
	if m.panels[PanelTaps].selectedTrusted() != nil {
		m.tabs = trustedItemTabs
	}
	if m.activeTab >= len(m.tabs) {
		m.activeTab = 0
	}
}

// renderTrustedInfo is the Info tab of a trusted item: its name, kind and tap,
// whether that tap is trusted, and what trust means for the item alone.
func renderTrustedInfo(p *panelData, e brew.TrustEntry, width int) string {
	tap := e.Tap
	if tap == "" {
		tap = "—"
	}
	fields := []presentation.Field{
		{Label: "Name", Value: e.Name},
		{Label: "Type", Value: string(e.Type)},
		{Label: "Tap", Value: tap},
		{Label: "Tap trusted", Value: p.tapTrustWord(e.Tap)},
	}
	note := style.NormalItem.Render("Trusted on its own: Homebrew may load it even if its tap is not trusted.")
	return presentation.Detail(fields, width) + "\n\n" + note
}

// tapTrustWord is the trust of the tap a trusted item belongs to: yes, no, or
// unknown when the taps were read without tap-info, the item has no tap, or the
// tap is not on the list.
func (p *panelData) tapTrustWord(tap string) string {
	if p.trustUnknown || tap == "" {
		return "unknown"
	}
	for _, t := range p.taps {
		if t.Name == tap {
			if t.Trusted || t.IsOfficial {
				return "yes"
			}
			return "no"
		}
	}
	return "unknown"
}
