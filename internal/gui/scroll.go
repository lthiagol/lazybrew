package gui

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"lazybrew/internal/gui/style"
)

// wrapCacheMax bounds the wrapped tabs the cache keeps: past it the cache
// starts again, so a long session over many formulae does not keep them all.
const wrapCacheMax = 16

// wrapEntry is one wrapped tab, with what it was rendered from. It is valid
// only while its wrapSource is the same.
type wrapEntry struct {
	src  wrapSource
	rows []string
}

// wrapSource is what a kept tab's rows are drawn from, beside its key. For a
// Files or Used By tab it is the tab's content; for a tap's Formulae tab it is
// the tap's names, by identity: a read makes a new slice and never changes one
// in place, so the first name's address and the count name the same list. The
// rest is the installed lists the rows read and the theme. Two equal sources
// draw the same rows.
type wrapSource struct {
	text  string
	first *string
	count int
	gen   int
	known bool
	theme *style.Theme
}

// wrapCache holds the wrapped rows of the Files, Used By and tap Formulae tabs
// (cr3 AC-04).
type wrapCache struct {
	entries map[string]wrapEntry
	// renders counts the tab renders the cache did not have: a test hook.
	renders int
}

func newWrapCache() *wrapCache {
	return &wrapCache{entries: make(map[string]wrapEntry)}
}

// contentKey names the content the main area shows: the panel, the tab and the
// item the tab is about. A scroll position belongs to one such key, so moving
// the selection starts the next item at its top.
func (m Model) contentKey() string {
	return tabKey(m.activePanel, m.activeTab, tabItemName(m.panels[m.activePanel]))
}

// wrapContent wraps content to w cells and splits it into rows, the rows the
// main area can scroll through.
func wrapContent(content string, w int) []string {
	return strings.Split(lipgloss.NewStyle().Width(w).Render(content), "\n")
}

// tabDrawn is whether the main area draws the current tab's own content: no
// operation covers it, and the panel is neither loading without rows nor failed.
// Rows drawn otherwise would outlive the overlay, the spinner or the error.
func (m Model) tabDrawn() bool {
	p := m.panels[m.activePanel]
	return !m.opCovers() && !(p.loading && !p.loaded) && p.err == nil && tabItemName(p) != ""
}

// cachedTab reports whether the current tab keeps its wrapped rows, and what they
// are drawn from. Only the Files and Used By tabs, and a tap's Formulae tab, keep
// them: the others draw from data that changes without their key changing.
//
// The rows are kept only while renderContent draws them (cr3 F-r1-01): see tabDrawn.
func (m Model) cachedTab() (wrapSource, bool) {
	if !m.tabDrawn() {
		return wrapSource{}, false
	}
	src := wrapSource{
		gen:   m.panels[PanelFormulae].installedGen + m.panels[PanelCasks].installedGen,
		known: m.installedList(depFormula) != nil,
		theme: style.CurrentTheme,
	}
	switch {
	case m.activePanel == PanelFormulae && (m.activeTab == formulaFilesTab || m.activeTab == formulaUsesTab):
		text, ok := m.tabContent[m.contentKey()]
		src.text = text
		return src, ok
	case m.activePanel == PanelTaps && m.activeTab == tapFormulaeTab:
		p := m.panels[PanelTaps]
		t := p.selectedTap()
		if t == nil || p.selectedTrusted() != nil || len(t.FormulaNames) == 0 {
			return wrapSource{}, false
		}
		src.first, src.count = &t.FormulaNames[0], len(t.FormulaNames)
		return src, true
	}
	return wrapSource{}, false
}

// mainRows is the main content wrapped to w cells, as the rows the main area
// scrolls through. A cached tab keeps its rows, so scrolling it does not render
// or wrap it again.
func (m Model) mainRows(w, h int) []string {
	src, cached := m.cachedTab()
	if !cached {
		return wrapContent(m.renderContent(w, h), w)
	}
	key := m.contentKey() + "|" + strconv.Itoa(w)
	if e, ok := m.wrap.entries[key]; ok && e.src == src {
		return e.rows
	}
	m.wrap.renders++
	rows := wrapContent(m.renderContent(w, h), w)
	if len(m.wrap.entries) >= wrapCacheMax {
		clear(m.wrap.entries)
	}
	m.wrap.entries[key] = wrapEntry{src: src, rows: rows}
	return rows
}

// scrolledContent is the main content cut to the window the scroll offset
// selects: h rows of w cells. The window never runs past the last row.
func (m Model) scrolledContent(w, h int) string {
	rows := m.mainRows(w, h)
	off := min(m.contentScroll[m.contentKey()], max(0, len(rows)-h))
	return fitBox(strings.Join(rows[off:min(off+h, len(rows))], "\n"), w, h)
}

// contentHeadRows is how many rows of the main content stay on screen above
// the scrolled part: a saved panel's line, or the Logs tab's header and its note
// when it has one. contentHead draws them.
func (m Model) contentHeadRows() int {
	if m.panelHead() != "" {
		return 1
	}
	if !m.onLogsTab() {
		return 0
	}
	if m.logsNote() {
		return 2
	}
	return 1
}

// scrollRows is how many rows of a main content area contentH rows tall scroll.
func (m Model) scrollRows(contentH int) int {
	return max(0, contentH-m.contentHeadRows())
}

// contentLast is the largest scroll offset that still fills the main content
// area: the offset at which the content's last row is on the area's bottom row.
func (m Model) contentLast() int {
	l := m.screenLayout()
	cw := contentWidthIn(l)
	h := m.scrollRows(l.contentH)
	return max(0, len(m.mainRows(cw, h))-h)
}

// scrollContentTo sets the main content's scroll offset to row, held between the
// first row and the last one that fills the content area.
func (m Model) scrollContentTo(row int) Model {
	key := m.contentKey()
	m.contentScroll[key] = min(max(0, row), m.contentLast())
	return m
}

// scrollContent moves the main content by delta rows, within its own length.
func (m Model) scrollContent(delta int) Model {
	return m.scrollContentTo(m.contentScroll[m.contentKey()] + delta)
}
