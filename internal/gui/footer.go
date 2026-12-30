package gui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"lazybrew/internal/gui/modal"
	"lazybrew/internal/gui/style"
)

// globalHints are the keys every panel answers to. They are the bottom bar's
// keys, centred, while no dialog or help is open.
var globalHints = []keyHint{
	keyArrows, keyNext, keyJump, keySearch, keyRefresh, keyLog, keyHelp, keyQuit,
}

// mainHints are the active panel's keys, the ones the bottom edge of the main box
// shows. A finished operation covers the main area, and Esc clears it, so its
// close key leads.
func (m Model) mainHints() []keyHint {
	if m.opState != nil && m.opState.Done() {
		return append([]keyHint{keyClose}, m.panelKeyHints()...)
	}
	return m.panelKeyHints()
}

// barHints are the keys the bottom bar shows: the open dialog's, else help's
// while help is open, else the global keys.
func (m Model) barHints() []keyHint {
	if m.activeModal != nil {
		return modalHints(m.activeModal)
	}
	if m.showHelp {
		return []keyHint{keyHelpOff}
	}
	return m.globalFooterHints()
}

// globalFooterHints are globalHints for the active panel. On the panels the `/`
// filter applies to, the panel's `/ filter` takes the place of `/ search`.
func (m Model) globalFooterHints() []keyHint {
	if !m.panels[m.activePanel].canFilter() {
		return globalHints
	}
	var hints []keyHint
	for _, h := range globalHints {
		if h == keySearch {
			h = keyFilter
		}
		hints = append(hints, h)
	}
	return hints
}

// panelKeyHints are the active panel's keys. The Services keys follow the
// selected service's state.
func (m Model) panelKeyHints() []keyHint {
	if m.activePanel == PanelServices {
		hints := servicesHints(m.panels[PanelServices])
		if m.activeTab == servicesLogsTab {
			hints = append(hints, svLogStream)
		}
		return hints
	}
	if m.activePanel == PanelTaps {
		return tapsHints(m.panels[PanelTaps])
	}
	if m.activePanel == PanelFormulae {
		return formulaeHints(m.panels[PanelFormulae])
	}
	if m.activePanel == PanelCasks {
		return casksHints(m.panels[PanelCasks])
	}
	if m.activePanel == PanelSearch {
		r, ok := m.selectedSearchRow()
		return searchHints(r, ok, m.searchInput.Focused())
	}
	if m.activePanel == PanelOutdated {
		return outdatedHints(m.panels[PanelOutdated])
	}
	return panelHints(m.activePanel)
}

// modalHints lists the keys a modal answers to, as the modal lists them in
// its Hints. A modal that lists none leaves the footer its close key.
func modalHints(mo modal.Modal) []keyHint {
	h, ok := mo.(modal.Hinter)
	if !ok {
		return []keyHint{keyClose}
	}
	var hints []keyHint
	for _, x := range h.Hints() {
		hints = append(hints, keyHint{key: x.Key, desc: x.Desc})
	}
	return hints
}

// mainKeysLine is the active panel's keys for the bottom edge of the main box, w
// cells wide. The keys leave from the right end until the row fits, and a row
// that lost any ends with a dim "…".
func (m Model) mainKeysLine(w int) string {
	keys := m.mainHints()
	if line := footerGroup(keys); lipgloss.Width(line) <= w {
		return line
	}
	for n := len(keys) - 1; n > 0; n-- {
		if line := footerGroup(keys[:n]) + style.MutedText.Render(" …"); lipgloss.Width(line) <= w {
			return line
		}
	}
	return ""
}

// renderBottomBar draws the bottom bar: one row of keys, centred on the screen.
// The global keys leave in footerDropOrder when the screen is too narrow for
// them; the arrow hint and ? help stay.
func (m Model) renderBottomBar() string {
	keys := m.barHints()
	for lipgloss.Width(footerGroup(keys)) > m.width {
		i := nextDroppable(keys)
		if i < 0 {
			break
		}
		keys = slices.Delete(slices.Clone(keys), i, i+1)
	}
	line := footerGroup(keys)
	left := max(0, (m.width-lipgloss.Width(line))/2)
	return fitFrame(strings.Repeat(" ", left)+line, m.width, bottomBarRows)
}

// footerDropOrder is the global keys in the order they leave a bar too narrow
// for all of them: the first goes first. The arrow hint and ? help never go.
var footerDropOrder = []string{"C", "R", "1-7", "tab", "/", "q"}

// nextDroppable is the index in keys of the key that goes next, or -1 when no
// droppable key is left.
func nextDroppable(keys []keyHint) int {
	for _, key := range footerDropOrder {
		if i := slices.IndexFunc(keys, func(h keyHint) bool { return h.key == key }); i >= 0 {
			return i
		}
	}
	return -1
}

// footerGroup draws one group's hints, each key in the accent and its word in the
// subtle text, separated by a dim dot.
func footerGroup(hints []keyHint) string {
	parts := make([]string, 0, len(hints))
	for _, h := range hints {
		parts = append(parts, style.AccentText.Render(h.key)+" "+style.SubtleText.Render(h.desc))
	}
	return strings.Join(parts, " "+style.MutedText.Render("·")+" ")
}
