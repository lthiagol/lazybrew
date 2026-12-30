package gui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/modal"
	"lazybrew/internal/gui/style"
)

// footerHints are every key the screen offers now: the open dialog's keys, or
// help's while help is open, else the active panel's keys and the global ones.
func (m Model) footerHints() []keyHint {
	if m.activeModal != nil || m.showHelp {
		return m.barHints()
	}
	return slices.Concat(m.mainHints(), m.barHints())
}

// mainBottom is the bottom edge of the main box on the screen m is on, with its
// styles removed. The box is the first mainH rows of the main column; the Log
// box, when open, sits below it.
func mainBottom(m *Model) string {
	l := m.screenLayout()
	rows := strings.Split(m.renderMainPanelIn(l), "\n")
	return plainLine(rows[l.mainH-1])
}

// barBlanks are the blanks left and right of the bottom bar's keys.
func barBlanks(m *Model) (left, right int) {
	plain := plainLine(m.renderBottomBar())
	left = len(plain) - len(strings.TrimLeft(plain, " "))
	right = len(plain) - len(strings.TrimRight(plain, " "))
	return left, right
}

// screenAt is a model sized to w by h, on panel id.
func screenAt(w, h int, id PanelID) *Model {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: w, Height: h})
	m.activePanel = id
	return m
}

// footerWidths is every width the bottom bar is checked at: the narrowest a
// terminal the TUI supports draws, to a width that holds the whole row.
func footerWidths() []int {
	var ws []int
	for w := 60; w <= 200; w++ {
		ws = append(ws, w)
	}
	return ws
}

// TestFooterBarFitsAtEveryWidth: at each width the bar is one row exactly the
// screen's width, it never ends with a separator, and the arrow hint and ? help
// always show.
func TestFooterBarFitsAtEveryWidth(t *testing.T) {
	for _, w := range footerWidths() {
		m := screenAt(w, 40, PanelStatus)
		bar := m.renderBottomBar()
		if lipgloss.Height(bar) != 1 || lipgloss.Width(bar) != w {
			t.Fatalf("width %d: the bar is %d rows of %d cells", w, lipgloss.Height(bar), lipgloss.Width(bar))
		}
		plain := strings.TrimRight(plainLine(bar), " ")
		if strings.HasSuffix(plain, "·") {
			t.Errorf("width %d: the bar ends with a separator: %q", w, plain)
		}
		if !strings.Contains(plain, keyArrows.key+" "+keyArrows.desc) || !strings.Contains(plain, "? help") {
			t.Errorf("width %d: the bar lacks the arrow hint or ? help: %q", w, plain)
		}
	}
}

// TestFooterDropsInTheStatedOrder holds the bar's drops to the rules, narrowing
// from 200 to 60 cells: the global keys leave in footerDropOrder, and once one is
// shown every later one is too. The arrow hint and ? help never go.
func TestFooterDropsInTheStatedOrder(t *testing.T) {
	byKey := func(key string) keyHint {
		i := slices.IndexFunc(globalHints, func(h keyHint) bool { return h.key == key })
		if i < 0 {
			t.Fatalf("footerDropOrder names %q, which the bar does not show", key)
		}
		return globalHints[i]
	}
	for w := 200; w >= 60; w-- {
		plain := plainLine(screenAt(w, 40, PanelStatus).renderBottomBar())
		shown := false
		for _, key := range footerDropOrder {
			h := byKey(key)
			present := strings.Contains(plain, h.key+" "+h.desc)
			if shown && !present {
				t.Errorf("width %d: %q was dropped before a key after it in footerDropOrder: %q", w, key, plain)
			}
			shown = shown || present
		}
	}
}

// TestFooterBarSeparatorsAreMuted: the dot between hints is drawn in the muted
// role on every theme, and keys in the accent.
func TestFooterBarSeparatorsAreMuted(t *testing.T) {
	defer style.ApplyTheme(style.DarkTheme())
	for _, th := range []*style.Theme{style.DarkTheme(), style.LightTheme()} {
		style.ApplyTheme(th)
		bar := screenAt(200, 40, PanelStatus).renderBottomBar()
		if !strings.Contains(bar, sgrColor("38", th.Muted)+"m·") {
			t.Errorf("dot separator is not in the muted role")
		}
		if !strings.Contains(bar, sgrColor("38", th.Accent)+"m") {
			t.Errorf("keys are not in the accent role")
		}
	}
}

// TestFooterNeverRepeatsAKey (lb29 r2 F-r1-04): on every panel, with or without a
// finished operation over it, no key is offered twice.
func TestFooterNeverRepeatsAKey(t *testing.T) {
	for id := PanelStatus; id <= PanelSearch; id++ {
		for _, done := range []bool{false, true} {
			m := newTestModel()
			m.activePanel = id
			if done {
				m.opState = &Operation{Status: opSuccess}
			}
			seen := map[string]bool{}
			for _, h := range m.footerHints() {
				if seen[h.key] {
					t.Errorf("%s (operation done %v): %q is offered twice", id, done, h.key)
				}
				seen[h.key] = true
			}
		}
	}
}

// TestMainBoxFootHoldsThePanelsKeys: at 80, 100, 120, 160 and 200 columns, on
// every panel, the main box's bottom edge is exactly the main column's width, it
// starts with ╰ and ends with ─╯, and it holds the panel's first key. The bottom
// bar holds none of the panel's own keys.
func TestMainBoxFootHoldsThePanelsKeys(t *testing.T) {
	for _, w := range []int{80, 100, 120, 160, 200} {
		for id := PanelStatus; id <= PanelSearch; id++ {
			m := screenAt(w, 40, id)
			if id == PanelSearch {
				m.searchInput.Focus() // as the panel opens
			}
			l := m.screenLayout()
			bottom := mainBottom(m)
			if got := lipgloss.Width(bottom); got != l.mainW {
				t.Errorf("%s at %d columns: the box's bottom edge is %d cells, want %d: %q", id, w, got, l.mainW, bottom)
			}
			if !strings.HasPrefix(bottom, "╰") || !strings.HasSuffix(bottom, "─╯") {
				t.Errorf("%s at %d columns: the bottom edge is not ╰…─╯: %q", id, w, bottom)
			}
			first := m.mainHints()[0]
			if !strings.Contains(bottom, first.key+" "+first.desc) {
				t.Errorf("%s at %d columns: the bottom edge lacks %q %q: %q", id, w, first.key, first.desc, bottom)
			}
			missing := false
			for _, h := range m.mainHints() {
				missing = missing || !strings.Contains(bottom, h.key+" "+h.desc)
			}
			last := m.mainHints()[len(m.mainHints())-1]
			want := last.desc + " ─╯"
			if missing {
				want = " … ─╯"
			}
			if !strings.HasSuffix(bottom, want) {
				t.Errorf("%s at %d columns: the bottom edge does not end with %q: %q", id, w, want, bottom)
			}
			bar := plainLine(m.renderBottomBar())
			for _, h := range m.panelKeyHints() {
				if slices.Contains(globalHints, h) {
					continue
				}
				if strings.Contains(bar, h.key+" "+h.desc) {
					t.Errorf("%s at %d columns: the bottom bar holds the panel's %q %q", id, w, h.key, h.desc)
				}
			}
		}
	}
}

// TestStatusBoxFootLeavesKeysFromTheRight: Status has eight keys, copy last. At
// 200 columns all eight show with no …. At 120 there is room for six, and at 80 for
// three; the edge then ends with "… ─╯".
func TestStatusBoxFootLeavesKeysFromTheRight(t *testing.T) {
	if wide := mainBottom(screenAt(200, 40, PanelStatus)); !strings.Contains(wide, "m missing · Enter open · y copy ─╯") || strings.Contains(wide, "…") {
		t.Errorf("Status box edge at 200 columns = %q, want all eight keys and no …", wide)
	}
	mid := mainBottom(screenAt(120, 40, PanelStatus))
	if !strings.HasSuffix(mid, "c cleanup · d doctor · A autoremove · B brewfile · v vulns · m missing … ─╯") {
		t.Errorf("Status box edge at 120 columns = %q, want six keys then …", mid)
	}
	narrow := mainBottom(screenAt(80, 40, PanelStatus))
	if !strings.HasSuffix(narrow, "c cleanup · d doctor · A autoremove … ─╯") {
		t.Errorf("Status box edge at 80 columns = %q, want three keys then …", narrow)
	}
}

// TestBottomBarIsCentred: the bar's keys sit in the middle of the screen, the
// blanks either side differing by at most one cell. At 80 columns it holds ? help
// and q quit.
func TestBottomBarIsCentred(t *testing.T) {
	for _, w := range []int{80, 120, 200} {
		left, right := barBlanks(screenAt(w, 40, PanelStatus))
		if left == 0 || right-left > 1 || left-right > 1 {
			t.Errorf("%d columns: the bar has %d blanks left and %d right, want centred", w, left, right)
		}
	}
	plain := plainLine(screenAt(80, 40, PanelStatus).renderBottomBar())
	for _, want := range []string{"? help", "q quit"} {
		if !strings.Contains(plain, want) {
			t.Errorf("80 columns: the bar = %q, want it to hold %q", plain, want)
		}
	}
}

// TestDialogKeysAreCentred: while a dialog is open the bar holds its keys, centred,
// in place of the global ones.
func TestDialogKeysAreCentred(t *testing.T) {
	m := screenAt(120, 40, PanelFormulae)
	m.activeModal = modal.NewConfirmModal(modal.ActionDanger, "Uninstall bash", "Remove bash?")
	if plain := plainLine(m.renderBottomBar()); strings.TrimSpace(plain) != "y yes · n no · esc cancel" {
		t.Errorf("bar with a dialog open = %q, want its keys", plain)
	}
	if left, right := barBlanks(m); right-left > 1 || left-right > 1 {
		t.Errorf("the dialog's keys sit at %d blanks left and %d right, want centred", left, right)
	}
}

// TestFinishedOperationEscCloseLeadsTheBox: a finished operation covers the main
// area, so its esc close leads the box's keys.
func TestFinishedOperationEscCloseLeadsTheBox(t *testing.T) {
	m := screenAt(120, 40, PanelFormulae)
	m.opState = &Operation{Status: opSuccess}
	if bottom := mainBottom(m); !strings.Contains(bottom, " esc close · U upgrade all · L leaves · y copy ") {
		t.Errorf("box edge over a finished operation = %q, want esc close first", bottom)
	}
}

// TestLogBoxBottomEdgeIsPlain: the Log box sits under the main box, and its
// bottom edge stays plain.
func TestLogBoxBottomEdgeIsPlain(t *testing.T) {
	m := screenAt(120, 40, PanelFormulae)
	l := m.screenLayout()
	if l.logH == 0 {
		t.Fatal("the Log box is not shown at 120x40, so the test has nothing to check")
	}
	rows := strings.Split(m.renderMainPanelIn(l), "\n")
	if want := "╰" + strings.Repeat("─", l.mainW-2) + "╯"; plainLine(rows[l.mainH+l.logH-1]) != want {
		t.Errorf("Log box bottom edge = %q, want the plain %q", plainLine(rows[l.mainH+l.logH-1]), want)
	}
}

// footerOfRow is the footer of panel id once set has filled its list and the
// cursor sits on the first row.
func footerOfRow(id PanelID, set func(m *Model)) []keyHint {
	m := newTestModel()
	m.activePanel = id
	set(m)
	return m.mainHints()
}

// TestFormulaeFooterOrder: the footer leads with the selected formula's keys in
// this order. u leads only when the formula is outdated, and p reads unpin when
// it is pinned. With no row, only the keys that need none show.
func TestFormulaeFooterOrder(t *testing.T) {
	withRow := func(f brew.Formula) []keyHint {
		return footerOfRow(PanelFormulae, func(m *Model) { m.panels[PanelFormulae].formulae = []brew.Formula{f} })
	}
	cases := map[string]struct {
		got  []keyHint
		want []keyHint
	}{
		"outdated": {withRow(brew.Formula{Name: "a", Outdated: true}),
			[]keyHint{keyUpgradeSelected, fRemove, fReinstall, fPin, keyUpgradeAll, fLeaves, fFetch, keyCopy}},
		"outdated and pinned": {withRow(brew.Formula{Name: "a", Outdated: true, Pinned: true}),
			[]keyHint{fUnpin, fRemove, fReinstall, keyUpgradeAll, fLeaves, fFetch, keyCopy}},
		"pinned": {withRow(brew.Formula{Name: "a", Pinned: true}),
			[]keyHint{fRemove, fReinstall, fUnpin, keyUpgradeAll, fLeaves, fFetch, keyCopy}},
		"current": {withRow(brew.Formula{Name: "a"}),
			[]keyHint{fRemove, fReinstall, fPin, keyUpgradeAll, fLeaves, fFetch, keyCopy}},
		"no row": {footerOfRow(PanelFormulae, func(m *Model) {}),
			[]keyHint{keyUpgradeAll, fLeaves, keyCopy}},
	}
	for name, c := range cases {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("Formulae footer, %s = %v, want %v", name, c.got, c.want)
		}
	}
}

// TestCasksFooterOrder: as Formulae, with the zap key after remove, and no pin or
// leaves keys.
func TestCasksFooterOrder(t *testing.T) {
	withRow := func(c brew.Cask) []keyHint {
		return footerOfRow(PanelCasks, func(m *Model) { m.panels[PanelCasks].casks = []brew.Cask{c} })
	}
	cases := map[string]struct {
		got  []keyHint
		want []keyHint
	}{
		"outdated": {withRow(brew.Cask{Name: "a", Outdated: true}),
			[]keyHint{cUpgrade, cRemove, cZap, cReinstall, keyUpgradeAll, cFetch, keyCopy}},
		"current": {withRow(brew.Cask{Name: "a"}),
			[]keyHint{cRemove, cZap, cReinstall, keyUpgradeAll, cFetch, keyCopy}},
		"no row": {footerOfRow(PanelCasks, func(m *Model) {}),
			[]keyHint{keyUpgradeAll, keyCopy}},
	}
	for name, c := range cases {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("Casks footer, %s = %v, want %v", name, c.got, c.want)
		}
	}
}

// TestSearchFooterOrder: Enter leads; an installed row gets x uninstall, any other
// row gets i install, and F fetch follows a row. With no row only Enter shows.
func TestSearchFooterOrder(t *testing.T) {
	withRow := func(r brew.SearchResult) []keyHint {
		return footerOfRow(PanelSearch, func(m *Model) { m.searchResults = []brew.SearchResult{r} })
	}
	cases := map[string]struct {
		got  []keyHint
		want []keyHint
	}{
		"installed row": {withRow(brew.SearchResult{Name: "jq", IsFormula: true, Installed: true}),
			[]keyHint{sDetails, sUninstall, sFetch}},
		"not installed row": {withRow(brew.SearchResult{Name: "jq", IsFormula: true}),
			[]keyHint{sDetails, sInstall, sFetch}},
		"typing in the box": {footerOfRow(PanelSearch, func(m *Model) {
			m.searchResults = []brew.SearchResult{{Name: "jq", IsFormula: true}}
			m.searchInput.Focus()
		}), []keyHint{sExecute}},
		"no row": {footerOfRow(PanelSearch, func(m *Model) {}), nil},
	}
	for name, c := range cases {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("Search footer, %s = %v, want %v", name, c.got, c.want)
		}
	}
}

// TestDetailViewsDoNotRepeatTheirKeys: the Info views of a tap and of a trusted
// item name their keys in the bottom border only, not in the body.
func TestDetailViewsDoNotRepeatTheirKeys(t *testing.T) {
	p := newTestModel().panels[PanelTaps]
	p.taps = []brew.Tap{{Name: "a/b", Installed: true, Trusted: true}}
	p.setTapRows()
	if text := renderTapInfo(p, 100); strings.Contains(text, "untap") {
		t.Errorf("Tap Info repeats its keys:\n%s", text)
	}
	trusted := brew.TrustEntry{Name: "a/b/c", Type: brew.TrustTypeFormula, Tap: "a/b"}
	if text := renderTrustedInfo(p, trusted, 100); strings.Contains(text, "t untrust") {
		t.Errorf("trusted item's Info repeats its keys:\n%s", text)
	}
}

// TestMainBoxBottomEdgeClickChangesNothing: the main box's bottom edge, the row
// that holds its keys, is not clickable: a click there changes no panel or tab.
func TestMainBoxBottomEdgeClickChangesNothing(t *testing.T) {
	m := screenAt(140, 40, PanelFormulae)
	m.cfg.GUI.Mouse = true
	l := m.screenLayout()
	nm, _ := m.Update(tea.MouseClickMsg{X: l.sideW + 5, Y: headerRows + l.mainH - 1, Button: tea.MouseLeft})
	if got := nm.(Model); got.activePanel != PanelFormulae || got.activeTab != m.activeTab {
		t.Fatalf("a click on the main box's bottom edge moved to panel %v tab %d, want Formulae tab %d",
			got.activePanel, got.activeTab, m.activeTab)
	}
}

// TestBorderKeepsItsColourBesideTheKeys: the bottom edge is drawn in the border's
// colour on both sides of the keys.
func TestBorderKeepsItsColourBesideTheKeys(t *testing.T) {
	edge := lipgloss.NewStyle().Foreground(style.FocusColor)
	rows := strings.Split(panelFoot(titled("t"), borderLabel{}, "x", "k key", 20, 3, true), "\n")
	if want := edge.Render("╰"+strings.Repeat("─", 10)) + " k key " + edge.Render("─╯"); rows[2] != want {
		t.Errorf("bottom edge = %q, want %q", rows[2], want)
	}
}
