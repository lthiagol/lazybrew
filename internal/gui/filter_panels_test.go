package gui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/modal"
	"lazybrew/internal/gui/style"
)

// outdatedFilterModel is the Outdated panel landed with the formulae and casks, as
// its read lands them, with its writes recorded by r.
func outdatedFilterModel(r *searchUninstallRunner, formulae []brew.Formula, casks []brew.Cask) *Model {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 120, Height: 40})
	m.client = brew.NewClient(r.mock())
	m = sendKey(m, "4")
	msg := DataLoadedMsg{PanelID: PanelOutdated, Formulae: formulae, Casks: casks, Items: outdatedRowNames(formulae, casks)}
	return updateModel(m, landed(m, msg))
}

// pressNamed sends the key named as the key tables name it: "space" is the Space
// key, anything else is its text.
func pressNamed(m *Model, key string) *Model {
	if key == "space" {
		return sendSpecial(m, tea.KeySpace)
	}
	return sendKey(m, key)
}

// filterFor opens the `/` filter on the active panel, types query and leaves the
// input with Enter, so the keys after it act on the list again.
func filterFor(m *Model, query string) *Model {
	return sendSpecial(typeText(sendKey(m, "/"), query), tea.KeyEnter)
}

// servicesFilterModel is the Services panel with the named services running, the
// rows as the read lands them.
func servicesFilterModel(t *testing.T, names ...string) (*Model, *[][]string) {
	t.Helper()
	var services []brew.Service
	for _, n := range names {
		services = append(services, runningService(n))
	}
	return servicesActionModel(t, services)
}

// TestOutdatedFilterUpgradeActsOnTheShownRow: u on a filtered Outdated list upgrades
// the row on screen, not the row the full list would give that cursor index.
func TestOutdatedFilterUpgradeActsOnTheShownRow(t *testing.T) {
	r := &searchUninstallRunner{installed: map[string]bool{}}
	m := outdatedFilterModel(r, []brew.Formula{{Name: "jq"}, {Name: "wget"}}, []brew.Cask{{Name: "firefox"}})
	m = filterFor(m, "fire")
	if got := m.panels[PanelOutdated].selectedName(); got != "firefox" {
		t.Fatalf("cursor on %q under the filter, want firefox", got)
	}
	m = sendKey(m, "u")
	confirmAndRun(t, m)
	wantWrites(t, r, "upgrade --cask firefox")
}

// TestOutdatedSameNameKeepsTheKindOfTheCursorRow: a formula and a cask that share a
// name keep the cursor on the kind it was on, through a refresh and through Esc.
func TestOutdatedSameNameKeepsTheKindOfTheCursorRow(t *testing.T) {
	formulae := []brew.Formula{{Name: "alpha"}, {Name: "dup"}}
	casks := []brew.Cask{{Name: "dup"}, {Name: "zeta"}}
	m := outdatedFilterModel(&searchUninstallRunner{installed: map[string]bool{}}, formulae, casks)
	m = sendSpecial(typeText(sendKey(m, "/"), "d"), tea.KeyEnter)
	m = sendKey(m, "j")
	p := m.panels[PanelOutdated]
	cask := rowKind{cask: true}
	if p.selected != 1 || p.selectedKind() != cask || p.selectedName() != "dup" {
		t.Fatalf("cursor = %d (%q, kind %+v), want the cask dup at 1", p.selected, p.selectedName(), p.selectedKind())
	}

	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Formulae: formulae, Casks: casks, Items: outdatedRowNames(formulae, casks)}))
	if p = m.panels[PanelOutdated]; p.selected != 1 || p.selectedKind() != cask {
		t.Fatalf("after a refresh the cursor is at %d (kind %+v), want the cask dup at 1", p.selected, p.selectedKind())
	}

	m = sendSpecial(m, tea.KeyEscape)
	if p = m.panels[PanelOutdated]; len(p.items) != 4 || p.selected != 2 || p.selectedKind() != cask {
		t.Fatalf("Esc: %d rows, cursor at %d (kind %+v), want 4 rows and the cask dup at 2", len(p.items), p.selected, p.selectedKind())
	}
}

// TestOutdatedHeaderAndLabelCountTheFullList: a filter does not change the header's
// outdated count; the sidebar label shows the matches against all of them.
func TestOutdatedHeaderAndLabelCountTheFullList(t *testing.T) {
	m := outdatedFilterModel(&searchUninstallRunner{installed: map[string]bool{}},
		[]brew.Formula{{Name: "jq"}, {Name: "wget"}, {Name: "fzf"}}, []brew.Cask{{Name: "firefox"}})
	m = filterFor(m, "zzz")
	if n, ok := m.headerCount(PanelOutdated); !ok || n != 4 {
		t.Fatalf("header outdated count = %d (known %v) under a filter, want 4", n, ok)
	}
	p := m.panels[PanelOutdated]
	if label := ansi.Strip(m.sidebarLabel(p).full); !strings.Contains(label, "0/4") {
		t.Fatalf("sidebar label = %q, want 0/4", label)
	}
	if _, ok := m.outdatedFormula("jq"); !ok {
		t.Fatal("the vulns report must still find jq, which the filter hides")
	}
}

// TestOutdatedSpaceAndAActOnShownRows: a selection made before the filter survives
// it, and a acts on the rows shown only.
func TestOutdatedSpaceAndAActOnShownRows(t *testing.T) {
	r := &searchUninstallRunner{installed: map[string]bool{}}
	m := outdatedFilterModel(r, []brew.Formula{{Name: "alpha"}, {Name: "beta"}, {Name: "gamma"}}, nil)
	m = pressNamed(m, "space")
	m = filterFor(m, "beta")
	m = sendKey(m, "a")
	if len(m.batch.selected) != 2 || !m.batch.selected[batchKey{name: "alpha"}] || !m.batch.selected[batchKey{name: "beta"}] {
		t.Fatalf("selection = %v, want alpha (kept from before the filter) and beta (shown)", m.batch.selected)
	}
}

// TestOutdatedBatchUpgradesHiddenSelectionAndSaysSo: u with a selection upgrades
// every selected package, the ones the filter hides too, and the confirm says how
// many are hidden.
func TestOutdatedBatchUpgradesHiddenSelectionAndSaysSo(t *testing.T) {
	r := &searchUninstallRunner{installed: map[string]bool{}}
	m := outdatedFilterModel(r, []brew.Formula{{Name: "alpha"}, {Name: "beta"}, {Name: "gamma"}}, nil)
	m = pressNamed(m, "space")
	m = sendKey(m, "j")
	m = sendKey(m, "j")
	m = pressNamed(m, "space")
	m = filterFor(m, "beta")
	m = sendKey(m, "u")
	if len(m.batch.selected) != 2 {
		t.Fatalf("the filter dropped a selection: %v", m.batch.selected)
	}
	c, ok := m.activeModal.(*modal.ConfirmModal)
	if !ok {
		t.Fatalf("u with a selection opened %T, want the batch confirm", m.activeModal)
	}
	if !strings.Contains(c.Detail(), "Includes 2 hidden by the filter.") {
		t.Fatalf("confirm detail = %q, want it to count the 2 hidden packages", c.Detail())
	}
	if !strings.Contains(m.View().Content, "Upgrade 2 selected packages?") {
		t.Fatal("the confirm does not count both selected packages")
	}

	m.activeModal = nil
	res, cmd := m.handleModalResult(&modal.ConfirmResult{Confirmed: true}, nil)
	rm := res.(Model)
	execCmds(cmd)
	if got, want := unfinishedIDs(rm), "batch-upgrade:1:alpha batch-upgrade:1:gamma"; got != want {
		t.Fatalf("batch tasks = %q, want %q: the hidden packages are upgraded, in list order", got, want)
	}
}

// TestBatchConfirmWithoutFilterSaysNothingHidden: the detail names hidden packages
// only when the filter hides some.
func TestBatchConfirmWithoutFilterSaysNothingHidden(t *testing.T) {
	m := outdatedFilterModel(&searchUninstallRunner{installed: map[string]bool{}}, []brew.Formula{{Name: "alpha"}, {Name: "beta"}}, nil)
	m = pressNamed(m, "space")
	m = sendKey(m, "u")
	c, ok := m.activeModal.(*modal.ConfirmModal)
	if !ok {
		t.Fatalf("u with a selection opened %T, want the batch confirm", m.activeModal)
	}
	if strings.Contains(c.Detail(), "hidden") {
		t.Fatalf("confirm detail = %q, want no mention of hidden packages", c.Detail())
	}
}

// TestServicesFilterStopActsOnTheShownRow: S under a filter stops the service on
// screen, and the one the filter hides is left running.
func TestServicesFilterStopActsOnTheShownRow(t *testing.T) {
	m, calls := servicesFilterModel(t, "postgres", "redis")
	m = filterFor(m, "red")
	if got := m.panels[PanelServices].selectedName(); got != "redis" {
		t.Fatalf("cursor on %q under the filter, want redis", got)
	}
	m = sendKey(m, "S")
	confirmAndRun(t, m)
	if !hasCall(*calls, "services", "stop", "redis") {
		t.Fatalf("expected `brew services stop redis`, got %v", *calls)
	}
	for _, c := range *calls {
		if strings.Contains(strings.Join(c, " "), "postgres") {
			t.Fatalf("the hidden service was touched: %v", c)
		}
	}
}

// TestServicesFilterKeepsFullListAndCursorAcrossEsc: the query matches the service
// name; Esc gives the full list back with the cursor on the same service.
func TestServicesFilterKeepsFullListAndCursorAcrossEsc(t *testing.T) {
	m, _ := servicesFilterModel(t, "postgres", "redis", "redict")
	m = filterFor(m, "red")
	m = sendKey(m, "j")
	p := m.panels[PanelServices]
	if p.itemCount() != 2 || p.totalRows() != 3 || p.selectedName() != "redict" {
		t.Fatalf("filtered: %d shown of %d, cursor %q; want 2 of 3 and redict", p.itemCount(), p.totalRows(), p.selectedName())
	}
	m = sendSpecial(m, tea.KeyEscape)
	p = m.panels[PanelServices]
	if len(p.services) != 3 || p.selected != 2 || p.selectedName() != "redict" {
		t.Fatalf("Esc: %d services, cursor %d (%q); want 3, 2, redict", len(p.services), p.selected, p.selectedName())
	}
}

// TestServicesReloadUnderFilterKeepsCursorOrClamps: a reload under a filter keeps
// the cursor on its service, and a reload that drops it leaves a valid cursor.
func TestServicesReloadUnderFilterKeepsCursorOrClamps(t *testing.T) {
	m, _ := servicesFilterModel(t, "redis", "redict")
	m = filterFor(m, "red")
	m = sendKey(m, "j")
	reordered := []brew.Service{runningService("redict"), runningService("redis"), runningService("postgres")}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices, Services: reordered, Items: []string{"redict", "redis", "postgres"}}))
	if p := m.panels[PanelServices]; p.selectedName() != "redict" || p.itemCount() != 2 {
		t.Fatalf("after the reload: cursor %q, %d shown; want redict, 2 shown", p.selectedName(), p.itemCount())
	}

	gone := []brew.Service{runningService("postgres")}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices, Services: gone, Items: []string{"postgres"}}))
	if p := m.panels[PanelServices]; p.itemCount() != 0 || p.selected != 0 || p.selectedService() != nil {
		t.Fatalf("after a reload that drops every match: %d shown, cursor %d; want none, 0", p.itemCount(), p.selected)
	}
}

// TestTapsFilterKeepsTheParentOfAMatchingItem: a trusted item that matches keeps its
// tap in the list; the taps and trusted entries themselves stay whole.
func TestTapsFilterKeepsTheParentOfAMatchingItem(t *testing.T) {
	taps := []brew.Tap{{Name: "acme/fonts"}, {Name: "octo/tools"}}
	trusted := []brew.TrustEntry{trustedAt("acme/fonts/alpha", brew.TrustTypeFormula), trustedAt("octo/tools/cmd", brew.TrustTypeCommand)}
	m, _ := tapsTrustedModel(t, taps, trusted)
	m = filterFor(m, "alpha")

	p := m.panels[PanelTaps]
	if want := []string{"acme/fonts", "acme/fonts/alpha"}; strings.Join(p.items, " ") != strings.Join(want, " ") {
		t.Fatalf("rows under the filter = %v, want %v", p.items, want)
	}
	if len(p.taps) != 2 || len(p.trusted) != 2 {
		t.Fatalf("taps %d and trusted %d under the filter, want both whole (2, 2)", len(p.taps), len(p.trusted))
	}
	if p.itemCount() != 2 || p.totalRows() != 4 {
		t.Fatalf("label counts: %d shown of %d rows, want 2 of 4", p.itemCount(), p.totalRows())
	}
	m2, _ := tapsTrustedModel(t, taps, trusted)
	if n := m2.panels[PanelTaps].itemCount(); n != 2 {
		t.Fatalf("without a query the count is the taps: %d, want 2", n)
	}
}

// TestTapsFilterTKeyUntrustsTheShownItem: t on a trusted item under a filter asks to
// untrust that item and runs its untrust.
func TestTapsFilterTKeyUntrustsTheShownItem(t *testing.T) {
	m, calls := tapsTrustedModel(t, []brew.Tap{{Name: "acme/fonts"}, {Name: "octo/tools"}},
		[]brew.TrustEntry{trustedAt("acme/fonts/alpha", brew.TrustTypeFormula), trustedAt("octo/tools/cmd", brew.TrustTypeCommand)})
	m = filterFor(m, "alpha")
	m = sendKey(m, "j")
	if got := m.panels[PanelTaps].selectedName(); got != "acme/fonts/alpha" {
		t.Fatalf("cursor on %q, want acme/fonts/alpha", got)
	}
	m = sendKey(m, "t")
	confirmAndRun(t, m)
	if !hasCall(*calls, "untrust", "--formula", "acme/fonts/alpha") {
		t.Fatalf("expected `brew untrust --formula acme/fonts/alpha`, got %v", *calls)
	}
}

// TestTapsFilterXUntapsTheShownTap: x under a filter untaps the tap on screen.
func TestTapsFilterXUntapsTheShownTap(t *testing.T) {
	m, calls := tapsTrustedModel(t, []brew.Tap{{Name: "acme/fonts"}, {Name: "octo/tools"}}, nil)
	m = filterFor(m, "octo")
	m = sendKey(m, "x")
	confirmAndRun(t, m)
	if !hasCall(*calls, "untap", "octo/tools") {
		t.Fatalf("expected `brew untap octo/tools`, got %v", *calls)
	}
}

// TestTapsReloadUnderFilterKeepsCursorOrClamps: a reload under a filter keeps the
// cursor on its row, and a reload that drops the matches leaves a valid cursor.
func TestTapsReloadUnderFilterKeepsCursorOrClamps(t *testing.T) {
	taps := []brew.Tap{{Name: "acme/fonts"}, {Name: "octo/tools"}}
	m, _ := tapsTrustedModel(t, taps, []brew.TrustEntry{trustedAt("acme/fonts/beta", brew.TrustTypeFormula)})
	m = filterFor(m, "beta")
	m = sendKey(m, "j")
	before := []brew.TrustEntry{trustedAt("acme/fonts/alpha", brew.TrustTypeFormula), trustedAt("acme/fonts/beta", brew.TrustTypeFormula)}
	m = updateModel(m, landed(m, tapsMsg(taps, before)))
	if p := m.panels[PanelTaps]; p.selectedName() != "acme/fonts/beta" || p.selectedTrusted() == nil {
		t.Fatalf("after the reload the cursor is on %q, want the trusted item beta", p.selectedName())
	}

	m = updateModel(m, landed(m, tapsMsg(taps, nil)))
	if p := m.panels[PanelTaps]; p.itemCount() != 0 || p.selectedName() != "" || p.selectedTap() != nil {
		t.Fatalf("after a reload that drops the matches: %d shown, cursor on %q; want none", p.itemCount(), p.selectedName())
	}
}

// TestOutdatedFilterDoesNotLetLettersActWhileTyping: with the filter input focused,
// the letters that are action keys type into the query and act on nothing.
func TestOutdatedFilterDoesNotLetLettersActWhileTyping(t *testing.T) {
	r := &searchUninstallRunner{installed: map[string]bool{}}
	m := outdatedFilterModel(r, []brew.Formula{{Name: "jq"}}, []brew.Cask{{Name: "firefox"}})
	m = typeText(sendKey(m, "/"), "sSxtaurfT")
	if p := m.panels[PanelOutdated]; p.query != "sSxtaurfT" || !m.filterInput.Focused() {
		t.Fatalf("query %q, focused %v: the letters must type", p.query, m.filterInput.Focused())
	}
	if m.activeModal != nil || len(r.writesSeen()) != 0 || len(m.batch.selected) != 0 {
		t.Fatalf("a letter acted while typing: modal %T, writes %v, selected %v", m.activeModal, r.writesSeen(), m.batch.selected)
	}
}

// TestTypedActionLettersStayInTheFilterOnTapsAndServices: the same on Taps and
// Services, with the rows they act on in the list.
func TestTypedActionLettersStayInTheFilterOnTapsAndServices(t *testing.T) {
	m, calls := tapsTrustedModel(t, []brew.Tap{{Name: "octo/tools"}}, nil)
	m = typeText(sendKey(m, "/"), "sSxtaurfT")
	if p := m.panels[PanelTaps]; p.query != "sSxtaurfT" || m.activeModal != nil || len(*calls) != 0 {
		t.Fatalf("Taps: query %q, modal %T, calls %v", p.query, m.activeModal, *calls)
	}

	m, calls = servicesFilterModel(t, "redis")
	m = typeText(sendKey(m, "/"), "sSxtaurfT")
	if p := m.panels[PanelServices]; p.query != "sSxtaurfT" || m.activeModal != nil || len(*calls) != 0 {
		t.Fatalf("Services: query %q, modal %T, calls %v", p.query, m.activeModal, *calls)
	}
}

// TestNoMatchOnTheListsIsSafeForEveryAction: with a filter that matches nothing,
// every action key does nothing, panics on nothing, and writes nothing.
func TestNoMatchOnTheListsIsSafeForEveryAction(t *testing.T) {
	keys := []string{"s", "S", "r", "f", "x", "t", "T", "u", "a", "space"}
	build := map[PanelID]func(t *testing.T) (*Model, func() [][]string){
		PanelOutdated: func(t *testing.T) (*Model, func() [][]string) {
			r := &searchUninstallRunner{installed: map[string]bool{}}
			m := outdatedFilterModel(r, []brew.Formula{{Name: "jq"}}, nil)
			return m, func() [][]string { return r.writesSeen() }
		},
		PanelTaps: func(t *testing.T) (*Model, func() [][]string) {
			m, calls := tapsTrustedModel(t, []brew.Tap{{Name: "octo/tools"}}, nil)
			return m, func() [][]string { return *calls }
		},
		PanelServices: func(t *testing.T) (*Model, func() [][]string) {
			m, calls := servicesFilterModel(t, "redis")
			return m, func() [][]string { return *calls }
		},
	}
	for panel, setup := range build {
		for _, key := range keys {
			t.Run(panel.String()+"/"+key, func(t *testing.T) {
				m, writes := setup(t)
				m = filterFor(m, "zzz")
				if n := m.panels[panel].itemCount(); n != 0 {
					t.Fatalf("%d rows shown under a filter that matches none", n)
				}
				m = pressNamed(m, key)
				if got := writes(); len(got) != 0 {
					t.Fatalf("%s on an empty list ran %v", key, got)
				}
			})
		}
	}
}

// TestSlashFiltersTheFivePanelsNotSearch: / on Outdated, Taps and Services opens the
// filter on that panel; Search keeps its own key on Status.
func TestSlashFiltersTheFivePanelsNotSearch(t *testing.T) {
	for _, key := range []string{"4", "5", "6"} {
		m := sendKey(updateModel(newTestModel(), tea.WindowSizeMsg{Width: 120, Height: 40}), key)
		want := m.activePanel
		m = sendKey(m, "/")
		if m.activePanel != want || !m.filterInput.Focused() || m.searchInput.Focused() {
			t.Fatalf("/ on panel %v: panel %v, filter %v, search %v; want the filter on that panel", want, m.activePanel, m.filterInput.Focused(), m.searchInput.Focused())
		}
		if !m.panels[want].canFilter() {
			t.Fatalf("panel %v does not take the filter", want)
		}
	}
}

// errBoom is the read failure the failed-read tests land.
var errBoom = errors.New("brew read failed")

// TestFailedReadUnderFilterKeepsRowsAndCursor: a failed read under a query keeps the
// rows and the cursor on each of the three panels; Esc then gives the full list.
func TestFailedReadUnderFilterKeepsRowsAndCursor(t *testing.T) {
	build := map[PanelID]func(t *testing.T) (*Model, string, int){
		PanelOutdated: func(t *testing.T) (*Model, string, int) {
			m := outdatedFilterModel(&searchUninstallRunner{installed: map[string]bool{}},
				[]brew.Formula{{Name: "alpha"}, {Name: "beta"}, {Name: "gamma"}}, nil)
			return filterFor(m, "beta"), "beta", 3
		},
		PanelTaps: func(t *testing.T) (*Model, string, int) {
			m, _ := tapsTrustedModel(t, []brew.Tap{{Name: "acme/fonts"}, {Name: "octo/tools"}},
				[]brew.TrustEntry{trustedAt("acme/fonts/alpha", brew.TrustTypeFormula)})
			return sendKey(filterFor(m, "alpha"), "j"), "acme/fonts/alpha", 3
		},
		PanelServices: func(t *testing.T) (*Model, string, int) {
			m, _ := servicesFilterModel(t, "postgres", "redis", "redict")
			return sendKey(filterFor(m, "red"), "j"), "redict", 3
		},
	}
	for id, setup := range build {
		t.Run(id.String(), func(t *testing.T) {
			m, name, full := setup(t)
			p := m.panels[id]
			shown, cursor := len(p.items), p.selectedName()
			if cursor != name {
				t.Fatalf("cursor on %q under the filter, want %q", cursor, name)
			}

			m = updateModel(m, landed(m, DataLoadedMsg{PanelID: id, Err: errBoom}))
			if p = m.panels[id]; len(p.items) != shown || p.selectedName() != cursor {
				t.Fatalf("after the failed read: %d rows, cursor %q; want %d, %q", len(p.items), p.selectedName(), shown, cursor)
			}

			m = sendSpecial(m, tea.KeyEscape)
			if p = m.panels[id]; len(p.items) != full || p.selectedName() != name {
				t.Fatalf("Esc: %d rows, cursor %q; want %d, %q", len(p.items), p.selectedName(), full, name)
			}
		})
	}
}

// TestFilteredFailedFirstReadReadsAgainOnRevisit: a first read that fails while a
// query is set is read again when the panel is opened again. The query does not
// stop the retry, on the three panels.
func TestFilteredFailedFirstReadReadsAgainOnRevisit(t *testing.T) {
	for _, key := range []string{"4", "5", "6"} {
		t.Run(key, func(t *testing.T) {
			m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 80, Height: 24})
			m = sendKey(m, key)
			id := m.activePanel
			m = updateModel(m, landed(m, DataLoadedMsg{PanelID: id, Err: errBoom}))
			m = filterFor(m, "a")
			m = sendKey(m, "1")
			if m.panels[id].loading {
				t.Fatal("the panel reads while it is left")
			}

			m = sendKey(m, key)
			if p := m.panels[id]; !p.loading || p.err != nil {
				t.Fatalf("opened again: loading %v, err %v; want a new read", p.loading, p.err)
			}
		})
	}
}

// TestTapsFilterEscKeepsTheItemAndItsKind: on Taps, Esc from a filter puts the
// cursor back on the trusted item it was on, and t then untrusts that item.
func TestTapsFilterEscKeepsTheItemAndItsKind(t *testing.T) {
	taps := []brew.Tap{{Name: "acme/fonts"}, {Name: "octo/tools"}}
	trusted := []brew.TrustEntry{trustedAt("acme/fonts/alpha", brew.TrustTypeFormula), trustedAt("octo/tools/cmd", brew.TrustTypeCommand)}
	m, calls := tapsTrustedModel(t, taps, trusted)
	m = filterFor(m, "cmd")
	m = sendKey(m, "j")
	if got := m.panels[PanelTaps].selectedName(); got != "octo/tools/cmd" {
		t.Fatalf("cursor on %q under the filter, want octo/tools/cmd", got)
	}

	m = sendSpecial(m, tea.KeyEscape)
	p := m.panels[PanelTaps]
	if len(p.items) != 4 || len(p.tapRows) != 4 || p.selected != 3 || p.selectedName() != "octo/tools/cmd" || p.selectedTrusted() == nil {
		t.Fatalf("Esc: %d rows (%d tap rows), cursor %d on %q; want 4 rows and the item at 3", len(p.items), len(p.tapRows), p.selected, p.selectedName())
	}

	m = sendKey(m, "t")
	if !strings.Contains(m.View().Content, "Untrust command octo/tools/cmd?") {
		t.Fatal("t on the item does not name its kind in the confirm")
	}
	confirmAndRun(t, m)
	if !hasCall(*calls, "untrust", "--command", "octo/tools/cmd") {
		t.Fatalf("expected `brew untrust --command octo/tools/cmd`, got %v", *calls)
	}
}

// TestTapsFilterEscAfterReloadShowsTheNewRows: a reload under a filter keeps the
// cursor on its item and its kind, and Esc then shows the rows the reload brought.
func TestTapsFilterEscAfterReloadShowsTheNewRows(t *testing.T) {
	taps := []brew.Tap{{Name: "acme/fonts"}, {Name: "octo/tools"}}
	trusted := []brew.TrustEntry{trustedAt("acme/fonts/alpha", brew.TrustTypeFormula), trustedAt("octo/tools/cmd", brew.TrustTypeCommand)}
	m, _ := tapsTrustedModel(t, taps, trusted)
	m = filterFor(m, "cmd")
	m = sendKey(m, "j")

	grown := append([]brew.TrustEntry{trustedAt("acme/fonts/beta", brew.TrustTypeFormula)}, trusted...)
	m = updateModel(m, landed(m, tapsMsg(taps, grown)))
	if p := m.panels[PanelTaps]; p.selectedName() != "octo/tools/cmd" || p.selectedTrusted() == nil {
		t.Fatalf("after the reload the cursor is on %q, want the trusted item cmd", p.selectedName())
	}

	m = sendSpecial(m, tea.KeyEscape)
	want := []string{"acme/fonts", "acme/fonts/alpha", "acme/fonts/beta", "octo/tools", "octo/tools/cmd"}
	if p := m.panels[PanelTaps]; slices.Compare(p.items, want) != 0 || p.selected != 4 || len(p.tapRows) != 5 {
		t.Fatalf("Esc: rows %v (%d tap rows), cursor %d; want %v, cursor 4", p.items, len(p.tapRows), p.selected, want)
	}
}

// TestTapsSameNameFormulaAndCaskKeepTheCursorKind: a trusted formula and a trusted
// cask of one full name. Esc from a filter keeps the cursor on the cask, and the
// untrust names and runs the cask.
func TestTapsSameNameFormulaAndCaskKeepTheCursorKind(t *testing.T) {
	m, calls := tapsTrustedModel(t, []brew.Tap{{Name: "acme/x"}},
		[]brew.TrustEntry{trustedAt("acme/x/foo", brew.TrustTypeFormula), trustedAt("acme/x/foo", brew.TrustTypeCask)})
	m = filterFor(m, "foo")
	m = sendKey(m, "j")
	m = sendKey(m, "j")
	if p := m.panels[PanelTaps]; p.selected != 2 || p.selectedKind() != (rowKind{trust: brew.TrustTypeCask}) {
		t.Fatalf("under the filter the cursor is at %d, kind %+v; want the cask at 2", p.selected, p.selectedKind())
	}

	m = sendSpecial(m, tea.KeyEscape)
	if p := m.panels[PanelTaps]; p.selected != 2 || p.selectedTrusted() == nil || p.selectedTrusted().Type != brew.TrustTypeCask {
		t.Fatalf("Esc: cursor at %d, want the cask at 2", p.selected)
	}

	m = sendKey(m, "t")
	if !strings.Contains(m.View().Content, "Untrust cask acme/x/foo?") {
		t.Fatal("t on the cask does not name its kind in the confirm")
	}
	confirmAndRun(t, m)
	if !hasCall(*calls, "untrust", "--cask", "acme/x/foo") {
		t.Fatalf("expected `brew untrust --cask acme/x/foo`, got %v", *calls)
	}
}

// TestOutdatedBatchUpgradesHiddenCaskWithItsFlag: a selected cask that the filter
// hides is upgraded by the batch, as a cask.
func TestOutdatedBatchUpgradesHiddenCaskWithItsFlag(t *testing.T) {
	r := &searchUninstallRunner{installed: map[string]bool{}}
	m := outdatedFilterModel(r, []brew.Formula{{Name: "alpha"}}, []brew.Cask{{Name: "firefox"}})
	m = sendKey(m, "j")
	m = pressNamed(m, "space")
	m = filterFor(m, "alpha")
	m = sendKey(m, "u")
	if len(m.batch.selected) != 1 {
		t.Fatalf("the filter dropped the hidden cask's selection: %v", m.batch.selected)
	}
	confirmAndRun(t, m)
	wantWrites(t, r, "upgrade --cask firefox")
}

// TestOutdatedAOnShownRowsTwiceKeepsTheHiddenSelection: a second a under a filter
// deselects the shown rows only; the selected package the filter hides stays.
func TestOutdatedAOnShownRowsTwiceKeepsTheHiddenSelection(t *testing.T) {
	m := outdatedFilterModel(&searchUninstallRunner{installed: map[string]bool{}},
		[]brew.Formula{{Name: "alpha"}, {Name: "beta"}, {Name: "gamma"}}, nil)
	m = pressNamed(m, "space")
	m = filterFor(m, "beta")
	m = sendKey(m, "a")
	m = sendKey(m, "a")
	if len(m.batch.selected) != 1 || !m.batch.selected[batchKey{name: "alpha"}] {
		t.Fatalf("selection = %v, want only alpha, the one the filter hides", m.batch.selected)
	}
}

// TestOutdatedMarkFollowsTheKindOfASharedName: the selection mark is on the cask
// of a name a formula and a cask share, not on the formula of that name.
func TestOutdatedMarkFollowsTheKindOfASharedName(t *testing.T) {
	formulae := []brew.Formula{{Name: "alpha"}, {Name: "dup"}}
	casks := []brew.Cask{{Name: "dup"}}
	m := outdatedFilterModel(&searchUninstallRunner{installed: map[string]bool{}}, formulae, casks)
	batch := map[batchKey]bool{{name: "dup", cask: true}: true}
	p := m.panels[PanelOutdated]
	if formula := plainLine(p.sidebarRow(1, 40, batch, style.UnicodeIcons, false)); strings.Contains(formula, "●") {
		t.Fatalf("the formula dup is marked: %q", formula)
	}
	if cask := plainLine(p.sidebarRow(2, 40, batch, style.UnicodeIcons, false)); !strings.Contains(cask, "●") {
		t.Fatalf("the cask dup is not marked: %q", cask)
	}
}

// TestFilterIsOnTheHelpOfTheListPanels: the help of Outdated, Taps and Services
// lists the `/` filter, which those panels take.
func TestFilterIsOnTheHelpOfTheListPanels(t *testing.T) {
	for _, id := range []PanelID{PanelOutdated, PanelTaps, PanelServices} {
		if !slices.Contains(helpOn(id), keyFilter) {
			t.Errorf("the %s help does not list the / filter", id.Title())
		}
	}
}

// TestTapsTrustUnknownBeatsTheQueryCount: with the taps read without tap-info, the
// box label keeps the trust warning under a query, not the matches count.
func TestTapsTrustUnknownBeatsTheQueryCount(t *testing.T) {
	taps := []brew.Tap{{Name: "acme/fonts"}, {Name: "octo/tools"}}
	m, _ := tapsTrustedModel(t, taps, nil)
	msg := tapsMsg(taps, nil)
	msg.TrustUnknown = true
	m = updateModel(m, landed(m, msg))
	m = filterFor(m, "acme")
	p := m.panels[PanelTaps]
	if label := ansi.Strip(m.sidebarLabel(p).full); !strings.Contains(label, trustUnknownText) {
		t.Fatalf("sidebar label = %q under a query, want the trust warning", label)
	}
}
