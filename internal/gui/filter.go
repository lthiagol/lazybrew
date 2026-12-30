package gui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/style"
)

// canFilter is whether the `/` filter applies to the panel: the package, tap and
// service lists.
func (p *panelData) canFilter() bool {
	switch p.id {
	case PanelFormulae, PanelCasks, PanelOutdated, PanelTaps, PanelServices:
		return true
	}
	return false
}

// narrowed is whether a filter narrows the list: the leaves filter or the query.
// While it does, unfiltered* hold the full list.
func (p *panelData) narrowed() bool {
	return p.leavesActive || p.query != ""
}

// fullItems, fullFormulae and fullCasks are the list before any narrowing. The
// installed index and the untap count read them, so a filtered-out package
// still counts.
func (p *panelData) fullItems() []string {
	if p.narrowed() {
		return p.unfilteredItems
	}
	return p.items
}

func (p *panelData) fullFormulae() []brew.Formula {
	if p.narrowed() {
		return p.unfilteredFormulae
	}
	return p.formulae
}

func (p *panelData) fullCasks() []brew.Cask {
	if p.narrowed() {
		return p.unfilteredCasks
	}
	return p.casks
}

// fullServices and fullTapRows are the rows before a query narrows them: the
// readers that count or look up the whole list use them, not the rows on screen.
func (p *panelData) fullServices() []brew.Service {
	if p.narrowed() {
		return p.unfilteredServices
	}
	return p.services
}

func (p *panelData) fullTapRows() []tapRow {
	if p.narrowed() {
		return p.unfilteredTapRows
	}
	return p.tapRows
}

// fullView is the panel as it is with no filter: itself, or a copy that holds the
// full list. The dashboard's cards read it, so a filter never shortens them and
// their rows index the full list.
func (p *panelData) fullView() *panelData {
	if !p.narrowed() {
		return p
	}
	full := *p
	full.items = p.fullItems()
	full.formulae, full.casks = p.fullFormulae(), p.fullCasks()
	full.services, full.tapRows = p.fullServices(), p.fullTapRows()
	full.query, full.leavesActive = "", false
	return &full
}

// fullName is the name of row i of the full list, "" when there is none. Outdated
// lists the formulae, then the casks.
func (p *panelData) fullName(i int) string {
	switch p.id {
	case PanelFormulae:
		if i < len(p.unfilteredFormulae) {
			return p.unfilteredFormulae[i].Name
		}
	case PanelCasks:
		if i < len(p.unfilteredCasks) {
			return p.unfilteredCasks[i].Name
		}
	case PanelOutdated:
		if i < len(p.unfilteredFormulae) {
			return p.unfilteredFormulae[i].Name
		}
		if j := i - len(p.unfilteredFormulae); j < len(p.unfilteredCasks) {
			return p.unfilteredCasks[j].Name
		}
	}
	return ""
}

// fullRef is the Ref of row i of the full list, the name the leaves filter
// compares: a tap formula keeps its tap, a core formula is its short name.
func (p *panelData) fullRef(i int) string {
	if p.id == PanelFormulae && i < len(p.unfilteredFormulae) {
		return p.unfilteredFormulae[i].Ref()
	}
	return p.fullName(i)
}

// totalRows is how many rows the query narrows: the full list less what the
// leaves filter hides.
func (p *panelData) totalRows() int {
	switch p.id {
	case PanelTaps:
		return len(p.fullTapRows())
	case PanelServices:
		return len(p.fullServices())
	}
	if !p.leavesActive {
		return len(p.fullItems())
	}
	n := 0
	for i := range p.fullItems() {
		if p.leaves[p.fullRef(i)] {
			n++
		}
	}
	return n
}

// keepFull holds the full list while a filter narrows it.
func (p *panelData) keepFull() {
	p.unfilteredItems = p.items
	p.unfilteredFormulae = p.formulae
	p.unfilteredCasks = p.casks
	p.unfilteredServices = p.services
	p.unfilteredTapRows = p.tapRows
}

// queryMatches is whether a name passes the query: a case-insensitive substring.
func (p *panelData) queryMatches(name string) bool {
	return p.query == "" || strings.Contains(strings.ToLower(name), strings.ToLower(p.query))
}

// narrow rebuilds the rows from the full list: the rows the filters keep. The
// cursor stays on the row called name and kind (see selectRow) when it is still
// listed, and is clamped otherwise.
func (p *panelData) narrow(name string, kind rowKind) {
	switch p.id {
	case PanelOutdated:
		p.narrowOutdated()
	case PanelServices:
		p.narrowServices()
	case PanelTaps:
		p.narrowTaps()
	default:
		p.narrowPackages()
	}
	p.indexInstalled()
	p.selectRow(name, kind)
	p.normalize()
}

// narrowPackages keeps the Formulae or Casks rows the leaves filter keeps and the
// query matches. items, formulae and casks stay index-aligned.
func (p *panelData) narrowPackages() {
	items := make([]string, 0, len(p.unfilteredItems))
	formulae := make([]brew.Formula, 0, len(p.unfilteredFormulae))
	casks := make([]brew.Cask, 0, len(p.unfilteredCasks))
	for i, item := range p.unfilteredItems {
		if p.leavesActive && !p.leaves[p.fullRef(i)] {
			continue
		}
		if !p.queryMatches(p.fullName(i)) {
			continue
		}
		items = append(items, item)
		if i < len(p.unfilteredFormulae) {
			formulae = append(formulae, p.unfilteredFormulae[i])
		}
		if i < len(p.unfilteredCasks) {
			casks = append(casks, p.unfilteredCasks[i])
		}
	}
	p.items = items
	p.formulae = formulae
	p.casks = casks
}

// narrowOutdated keeps the formulae and casks the query matches. The rows are the
// formulae, then the casks, as outdatedRowNames lists them.
func (p *panelData) narrowOutdated() {
	formulae := make([]brew.Formula, 0, len(p.unfilteredFormulae))
	for _, f := range p.unfilteredFormulae {
		if p.queryMatches(f.Name) {
			formulae = append(formulae, f)
		}
	}
	casks := make([]brew.Cask, 0, len(p.unfilteredCasks))
	for _, c := range p.unfilteredCasks {
		if p.queryMatches(c.Name) {
			casks = append(casks, c)
		}
	}
	p.formulae = formulae
	p.casks = casks
	p.items = outdatedRowNames(formulae, casks)
}

// narrowServices keeps the services the query matches.
func (p *panelData) narrowServices() {
	services := make([]brew.Service, 0, len(p.unfilteredServices))
	for _, s := range p.unfilteredServices {
		if p.queryMatches(s.Name) {
			services = append(services, s)
		}
	}
	p.services = services
	p.items = make([]string, len(services))
	for i, s := range services {
		p.items[i] = s.Name
	}
}

// narrowTaps keeps the Taps rows the query matches. taps and trusted are never
// narrowed: the rows index them.
func (p *panelData) narrowTaps() {
	p.tapRows = p.filterTapRows(p.unfilteredTapRows)
	p.items = p.tapRowNames(p.tapRows)
}

// restore gives the full list back once no filter narrows it, and keeps the
// cursor on the row called name and kind.
func (p *panelData) restore(name string, kind rowKind) {
	p.items = p.unfilteredItems
	p.formulae = p.unfilteredFormulae
	p.casks = p.unfilteredCasks
	p.services = p.unfilteredServices
	p.tapRows = p.unfilteredTapRows
	p.unfilteredItems = nil
	p.unfilteredFormulae = nil
	p.unfilteredCasks = nil
	p.unfilteredServices = nil
	p.unfilteredTapRows = nil
	p.indexInstalled()
	p.selectRow(name, kind)
	p.normalize()
}

// reapply narrows the list again, or restores it when no filter is on.
func (p *panelData) reapply(name string, kind rowKind) {
	if p.narrowed() {
		p.narrow(name, kind)
		return
	}
	p.restore(name, kind)
}

// rowKind is the kind of a row, for a name that more than one row can carry: a
// formula and a cask of one name on Outdated, a tap and a trusted item, or two
// trusted items of different types, on Taps. The zero value is what every other
// row is.
type rowKind struct {
	// cask is set on an Outdated cask row.
	cask bool
	// trust is the trust type of a Taps trusted item; "" on a tap.
	trust brew.TrustType
}

// kindAt is the kind of the row at index i; see rowKind.
func (p *panelData) kindAt(i int) rowKind {
	switch p.id {
	case PanelOutdated:
		return rowKind{cask: i >= len(p.formulae)}
	case PanelTaps:
		if r, ok := p.tapRowAt(i); ok && r.item >= 0 {
			return rowKind{trust: p.trusted[r.item].Type}
		}
	}
	return rowKind{}
}

// selectedKind is the kind of the row under the cursor.
func (p *panelData) selectedKind() rowKind {
	return p.kindAt(p.selected)
}

// selectRow moves the cursor to the row called name of kind kind. A name not
// listed, or listed only with another kind, leaves the cursor where it is.
func (p *panelData) selectRow(name string, kind rowKind) {
	if name == "" {
		return
	}
	for i := range p.items {
		if p.nameAt(i) == name && p.kindAt(i) == kind {
			p.selected = i
			return
		}
	}
}

// toggleLeaves narrows a Formulae panel to the leaves (the formulae that no
// other formula needs), or lifts that narrowing. The query, if any, stays on.
func (p *panelData) toggleLeaves(leaves []string) {
	name, kind := p.selectedName(), p.selectedKind()
	if p.leavesActive {
		p.leavesActive = false
		p.leaves = nil
	} else {
		if !p.narrowed() {
			p.keepFull()
		}
		p.leaves = make(map[string]bool, len(leaves))
		for _, l := range leaves {
			p.leaves[brew.RefOf(l)] = true
		}
		p.leavesActive = true
	}
	p.reapply(name, kind)
}

// setQuery sets the `/` filter's query. A query moves the cursor to the first
// match; clearing it keeps the cursor on the same row.
func (p *panelData) setQuery(q string) {
	if q == p.query {
		return
	}
	name, kind := p.selectedName(), p.selectedKind()
	if q != "" {
		name, kind = "", rowKind{}
		p.selected, p.offset = 0, 0
	}
	if !p.narrowed() {
		p.keepFull()
	}
	p.query = q
	p.reapply(name, kind)
}

// openFilter focuses the filter input on the active panel, with the panel's query
// in it.
func (m *Model) openFilter() tea.Cmd {
	m.filterInput.SetValue(m.panels[m.activePanel].query)
	m.filterInput.CursorEnd()
	// Focus first: the filter row it opens takes a row from the list.
	cmd := m.filterInput.Focus()
	m.syncVisibleRows()
	return cmd
}

// clearFilter drops the active panel's query and closes its input.
func (m *Model) clearFilter() {
	m.filterInput.Blur()
	m.filterInput.SetValue("")
	m.panels[m.activePanel].setQuery("")
	m.syncVisibleRows()
}

// filterKey answers a key while the filter input has focus. Up and down move the
// cursor, Enter keeps the filter, Esc clears it, and every other key is typed.
func (m Model) filterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.panels[m.activePanel]
	switch msg.String() {
	case "ctrl+c":
		return m.requestQuit()
	case "tab":
		cmd := m.nextPanel()
		return m, cmd
	case "shift+tab":
		cmd := m.prevPanel()
		return m, cmd
	case "up":
		p.up()
	case "down":
		p.down()
	case "enter":
		m.filterInput.Blur()
		m.syncVisibleRows()
	case "esc":
		m.clearFilter()
	default:
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		if q := m.filterInput.Value(); q != p.query {
			p.setQuery(q)
			m.syncVisibleRows()
			// The query can move the cursor to another row.
			if needsTabFetch(m.activePanel, m.activeTab) {
				cmd = tea.Batch(cmd, m.moveTabContent())
			}
		}
		return m, cmd
	}
	if needsTabFetch(m.activePanel, m.activeTab) {
		cmd := m.moveTabContent()
		return m, cmd
	}
	return m, nil
}

// filterRowShown is whether a sidebar box shows the filter row: while the input
// is open on it, or while its query is active.
func (m Model) filterRowShown(p *panelData) bool {
	if !p.canFilter() {
		return false
	}
	return p.query != "" || (m.filterInput.Focused() && p.id == m.activePanel)
}

// filterRows is 1 when the box shows the filter row, which takes a row of the box
// above its list, else 0.
func (m Model) filterRows(p *panelData) int {
	if m.filterRowShown(p) {
		return 1
	}
	return 0
}

// filterLine is the filter row of a sidebar box: "/ query", with the input when
// it has focus on this box. The input belongs to the active panel, so another
// box shows its own saved query (FB12).
func (m Model) filterLine(p *panelData) string {
	if !m.filterRowShown(p) {
		return ""
	}
	prompt := style.AccentText.Render("/ ")
	if m.filterInput.Focused() && p.id == m.activePanel {
		return prompt + m.filterInput.View()
	}
	return prompt + style.NormalItem.Render(p.query)
}
