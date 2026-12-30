package gui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/style"
)

// tapCoreFormulae loads the Formulae list with only the tap's tool installed:
// the core formula of the same short name is not.
func tapCoreFormulae(t *testing.T) *Model {
	t.Helper()
	m := newTestModel()
	m.icons = style.UnicodeIcons
	return updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"tool"},
		Formulae: []brew.Formula{{Name: "tool", FullName: "user/tap/tool", Version: "2.0"}}}))
}

// namedRow reports whether a row of out has the icon and then exactly the name
// as its name cell; hasRow matches a name inside a longer one, so it cannot tell
// "tool" from "user/tap/tool".
func namedRow(out, icon, name string) bool {
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == icon && f[1] == name {
			return true
		}
	}
	return false
}

// TestTapFormulaInstalledIsNotTheCoreOne: a row names its package by brew's
// name. The installed tap formula marks the tap's row, not the core one of the
// same short name, in a Used By list and in a tap's Formulae tab.
func TestTapFormulaInstalledIsNotTheCoreOne(t *testing.T) {
	m := tapCoreFormulae(t)

	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelCasks, Items: []string{}}))
	usedBy := ansi.Strip(m.renderUses("user/tap/tool\ntool", 80))
	if !namedRow(usedBy, "✔", "user/tap/tool") || namedRow(usedBy, "✔", "tool") || !namedRow(usedBy, "○", "tool") {
		t.Fatalf("Used By should mark only the tap's tool installed, got:\n%s", usedBy)
	}

	tapTab := ansi.Strip(renderTable(m.pkgColumns(), m.pkgRows([]string{"user/tap/tool", "tool"}, depFormula, ""), 80))
	if !namedRow(tapTab, "✔", "user/tap/tool") || !namedRow(tapTab, "○", "tool") {
		t.Fatalf("a tap's Formulae tab should mark only the tap's tool installed, got:\n%s", tapTab)
	}
}

// TestLeavesKeepTheTapFormulaNotTheCoreOne: the leaves filter keeps the row of
// the package brew listed, by its full name, and not the other package of the
// same short name.
func TestLeavesKeepTheTapFormulaNotTheCoreOne(t *testing.T) {
	p := &panelData{id: PanelFormulae}
	p.items = []string{"tool  2.0", "tool  1.0"}
	p.formulae = []brew.Formula{{Name: "tool", FullName: "homebrew/core/tool"}, {Name: "tool", FullName: "user/tap/tool"}}

	p.toggleLeaves([]string{"user/tap/tool"})
	if len(p.formulae) != 1 || p.formulae[0].FullName != "user/tap/tool" || p.totalRows() != 1 {
		t.Fatalf("leaves [user/tap/tool]: formulae %+v, total %d; want only the tap's tool", p.formulae, p.totalRows())
	}

	p.toggleLeaves(nil)
	p.toggleLeaves([]string{"tool"})
	if len(p.formulae) != 1 || p.formulae[0].FullName != "homebrew/core/tool" {
		t.Fatalf("leaves [tool]: formulae %+v; want only the core tool", p.formulae)
	}
}

// TestFailedLoadShowsItsErrorNotAnEmptyText: a panel whose load failed says so
// in the main pane, under the error, on every tab; no tab's empty text shows.
func TestFailedLoadShowsItsErrorNotAnEmptyText(t *testing.T) {
	empties := []string{
		noDependencies, noDependents, noFilesInstalled, "No package selected", "No caveats",
		"No cask selected", "No tap selected", "No formulae in this tap", "not loaded yet",
		"No selection", "No data", "Everything up to date", "No formulae installed",
		"No casks installed", "No custom taps", "No services configured", "Loading ∙", "Updating ∙",
	}
	cases := []struct {
		panel PanelID
		tab   int
	}{
		{PanelFormulae, formulaInfoTab}, {PanelFormulae, formulaDepsTab}, {PanelFormulae, formulaUsesTab},
		{PanelFormulae, formulaFilesTab}, {PanelFormulae, formulaCaveatsTab},
		{PanelCasks, caskInfoTab}, {PanelCasks, caskDepsTab}, {PanelCasks, caskCaveatsTab},
		{PanelOutdated, outdatedInfoTab}, {PanelOutdated, outdatedVersionsTab},
		{PanelTaps, tapInfoTab}, {PanelTaps, tapTrustTab}, {PanelTaps, tapFormulaeTab},
		{PanelServices, serviceInfoTab}, {PanelServices, servicesLogsTab},
		{PanelStatus, statusDashboardTab}, {PanelStatus, statusConfigTab}, {PanelStatus, statusMissingTab},
	}
	for _, c := range cases {
		m := newTestModel()
		m = updateModel(m, landed(m, DataLoadedMsg{PanelID: c.panel, Err: errors.New("brew timed out")}))
		m.activePanel, m.activeTab = c.panel, c.tab
		out := ansi.Strip(m.renderContent(80, 20))
		if !strings.Contains(out, "brew timed out") || !strings.Contains(out, "Press R to try again") {
			t.Errorf("panel %v tab %d: want the error and the retry line, got:\n%s", c.panel, c.tab, out)
		}
		for _, empty := range empties {
			if strings.Contains(out, empty) {
				t.Errorf("panel %v tab %d: a failed load shows the empty text %q:\n%s", c.panel, c.tab, empty, out)
			}
		}
	}
}

// TestServiceInfoFailureIsSaidOnLogsAndInfo: when `brew services info` failed,
// the Logs tab says why it has no log, and the Info view keeps the list's
// fields with the same line under them.
func TestServiceInfoFailureIsSaidOnLogsAndInfo(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices,
		Services:       []brew.Service{{Name: "redis", Status: brew.ServiceStarted, User: "agent"}},
		ServiceInfoErr: errors.New("info timed out")}))
	const line = "Could not read the service details: info timed out — press R to try again"

	m.activePanel, m.activeTab = PanelServices, servicesLogsTab
	logs := ansi.Strip(m.renderContent(100, 30))
	if !strings.Contains(logs, line) || strings.Contains(logs, "no stdout log") {
		t.Fatalf("Logs should say the details could not be read, got:\n%s", logs)
	}

	m.activeTab = serviceInfoTab
	info := ansi.Strip(m.renderContent(100, 30))
	if !strings.Contains(info, line) || !strings.Contains(info, "Status") {
		t.Fatalf("Info should keep the list's fields and say the details could not be read, got:\n%s", info)
	}
}

// TestServiceStatesShowBrewsWord: a service row shows brew's own word for its
// state, and none only when brew gave no status.
func TestServiceStatesShowBrewsWord(t *testing.T) {
	cases := []struct {
		status brew.ServiceStatus
		want   string
	}{
		{brew.ServiceScheduled, "scheduled"},
		{"unknown", "unknown"},
		{brew.ServiceError, "error"},
		{brew.ServiceNone, "none"},
		{"", "none"},
	}
	for _, c := range cases {
		if got := serviceCells(brew.Service{Name: "svc", Status: c.status}, style.UnicodeIcons).right; got != c.want {
			t.Errorf("status %q: right = %q, want %q", c.status, got, c.want)
		}
	}
}

// TestServicesCardCountsRunningErrorAndNotRunning: the card shows Running, then
// Error only when some service failed, then Not running for the rest.
func TestServicesCardCountsRunningErrorAndNotRunning(t *testing.T) {
	m := newTestModel()
	m.icons = style.UnicodeIcons

	m.status = statusSummary{Services: knownCount{N: 5, Known: true}, ServicesStarted: 1, ServicesError: 2}
	out := ansi.Strip(m.servicesBody(40))
	for _, want := range []string{"Running", "▶ 1", "Error", "✗ 2", "Not running", "■ 2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the Services card should show %q, got:\n%s", want, out)
		}
	}

	m.status = statusSummary{Services: knownCount{N: 4, Known: true}, ServicesStarted: 1}
	out = ansi.Strip(m.servicesBody(40))
	if strings.Contains(out, "Error") || !strings.Contains(out, "Not running") || !strings.Contains(out, "■ 3") {
		t.Fatalf("with no failed service the card has no Error line, got:\n%s", out)
	}
}

// TestServicesSummaryCountsErrorServices: the header and the dashboard read the
// failed services from the same counts, and forgetting the panel clears them.
func TestServicesSummaryCountsErrorServices(t *testing.T) {
	var s statusSummary
	s.absorbPanel(PanelServices, DataLoadedMsg{Services: []brew.Service{
		{Name: "a", Status: brew.ServiceStarted},
		{Name: "b", Status: brew.ServiceError},
		{Name: "c", Status: brew.ServiceError},
		{Name: "d", Status: brew.ServiceScheduled},
	}})
	if s.Services.N != 4 || s.ServicesStarted != 1 || s.ServicesError != 2 {
		t.Fatalf("absorbPanel: services %d, started %d, error %d; want 4, 1, 2", s.Services.N, s.ServicesStarted, s.ServicesError)
	}

	var fresh statusSummary
	fresh.fillUnknown(statusSummary{Services: knownCount{N: 4, Known: true}, ServicesStarted: 1, ServicesError: 2})
	if fresh.ServicesError != 2 {
		t.Fatalf("fillUnknown: ServicesError %d, want 2", fresh.ServicesError)
	}

	s.forgetPanel(PanelServices)
	if s.ServicesError != 0 || s.ServicesStarted != 0 {
		t.Fatalf("forgetPanel: error %d, started %d; want 0, 0", s.ServicesError, s.ServicesStarted)
	}
}

// TestOutdatedInfoUsesTheLoadedPackage: with the Formulae list loaded, the
// outdated Info shows the package's own fields.
func TestOutdatedInfoUsesTheLoadedPackage(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"tool"},
		Formulae: []brew.Formula{{Name: "tool", FullName: "user/tap/tool", Tap: "user/tap", Description: "A tool", Bottled: true, Version: "0.4.0"}}}))
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Items: []string{"tool"},
		Formulae: []brew.Formula{{Name: "tool", FullName: "user/tap/tool", Version: "0.4.0", NewVersion: "0.5.0", Outdated: true}}}))
	m.activePanel, m.activeTab = PanelOutdated, outdatedInfoTab

	out := ansi.Strip(m.renderContent(80, 20))
	for _, want := range []string{"user/tap", "A tool", "Bottled", "0.5.0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the outdated Info should show %q from the loaded list, got:\n%s", want, out)
		}
	}
}

// TestOutdatedInfoShowsOnlyWhatTheRowHolds: without the loaded list, the
// outdated Info draws the row's fields and no field the row did not read.
func TestOutdatedInfoShowsOnlyWhatTheRowHolds(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Items: []string{"ripgrep", "firefox"},
		Formulae: []brew.Formula{{Name: "ripgrep", FullName: "ripgrep", Version: "14.1.1", NewVersion: "14.1.2", Outdated: true}},
		Casks:    []brew.Cask{{Name: "firefox", Version: "134.0", NewVersion: "135.0", Outdated: true}}}))
	m.activePanel, m.activeTab = PanelOutdated, outdatedInfoTab

	m.panels[PanelOutdated].selected = 0
	formula := ansi.Strip(m.renderContent(80, 20))
	for _, want := range []string{"ripgrep", "14.1.1", "14.1.2", "Pinned"} {
		if !strings.Contains(formula, want) {
			t.Fatalf("a formula row should show %q, got:\n%s", want, formula)
		}
	}
	for _, unread := range []string{"Bottled", "Tap", "Homepage", "License", "Description"} {
		if strings.Contains(formula, unread) {
			t.Fatalf("a formula row shows %q, which the outdated read did not give:\n%s", unread, formula)
		}
	}

	m.panels[PanelOutdated].selected = 1
	cask := ansi.Strip(m.renderContent(80, 20))
	if !strings.Contains(cask, "135.0") || !strings.Contains(cask, "Pinned") {
		t.Fatalf("a cask row should show its latest version and its pinned field, got:\n%s", cask)
	}
}

// Used By lists casks beside formulae. A cask's row has no mark until the Casks
// list has loaded, then shows as installed at once.
func TestUsedByShowsInstalledCasks(t *testing.T) {
	m := newTestModel()
	m.icons = style.UnicodeIcons
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"jq"}, Formulae: []brew.Formula{{Name: "jq", Version: "1.7"}}}))
	m.activePanel, m.activeTab = PanelFormulae, formulaUsesTab
	m.tabContent[tabKey(PanelFormulae, formulaUsesTab, "jq")] = "user/tap/app\n"
	rows := func() string { return ansi.Strip(strings.Join(m.mainRows(80, 20), "\n")) }
	if got := rows(); !strings.Contains(got, "user/tap/app") || strings.Contains(got, "○") || strings.Contains(got, "✔") {
		t.Fatalf("before Casks loads the cask's state is not known, got:\n%s", got)
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelCasks, Items: []string{"app"}, Casks: []brew.Cask{{Name: "app", FullName: "user/tap/app", Version: "9.1"}}}))
	if got := rows(); !namedRow(got, "✔", "user/tap/app") || !strings.Contains(got, "9.1") {
		t.Fatalf("Used By should show the cask as installed with its version, got:\n%s", got)
	}
}

// A tap may declare its own package without the tap: it is found in that tap,
// and only there.
func TestSameTapDependencyIsFoundByItsShortName(t *testing.T) {
	m := newTestModel()
	m.icons = style.UnicodeIcons
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"helper"}, Formulae: []brew.Formula{{Name: "helper", FullName: "user/tap/helper", Version: "1.0"}}}))
	for tap, mark := range map[string]string{"user/tap": "✔", "homebrew/core": "○", "other/tap": "○"} {
		got := ansi.Strip(m.formulaDepsView(&brew.Formula{Name: "tool", Tap: tap, BuildDeps: []string{"helper"}}, 80))
		if !namedRow(got, mark, "helper") {
			t.Errorf("helper declared in %s: want %s, got:\n%s", tap, mark, got)
		}
	}
}

// brew outdated names a tap cask by its token, the Casks list by its full name:
// Info still finds the loaded cask.
func TestOutdatedInfoFindsATapCask(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelCasks, Items: []string{"app"}, Casks: []brew.Cask{{Name: "app", FullName: "user/tap/app", Tap: "user/tap", Homepage: "https://app.example", Version: "1.0"}}}))
	got := ansi.Strip(m.outdatedCaskInfo(brew.Cask{Name: "app", FullName: "app", Version: "1.0", NewVersion: "2.0", Outdated: true}, 80))
	if !strings.Contains(got, "https://app.example") || !strings.Contains(got, "2.0") {
		t.Fatalf("Info should take the cask from the Casks list, got:\n%s", got)
	}
}

// In a narrow pane the Logs error wraps, so the reason and the key still show.
func TestLogsErrorWrapsInANarrowPane(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices,
		Items: []string{"redis"}, Services: []brew.Service{{Name: "redis"}}, ServiceInfoErr: errors.New("brew services info timed out")}))
	m.activePanel, m.activeTab = PanelServices, servicesLogsTab
	got := strings.Join(strings.Fields(ansi.Strip(m.renderServiceLogs(40))), " ")
	if !strings.Contains(got, "timed out") || !strings.Contains(got, "press R to try again") {
		t.Fatalf("the reason or the key is cut: %q", got)
	}
}

// A list whose first load failed is not known, so its rows have no mark; a
// failed refresh keeps the marks of the list it had.
func TestFailedLoadLeavesInstalledMarksUnknown(t *testing.T) {
	m := newTestModel()
	m.icons = style.UnicodeIcons
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"jq"}, Formulae: []brew.Formula{{Name: "jq"}}}))
	failed := DataLoadedMsg{PanelID: PanelCasks, Err: errors.New("timed out")}
	m = updateModel(m, failed)
	if got := ansi.Strip(m.renderUses("app", 80)); !strings.Contains(got, "app") || strings.Contains(got, "○") {
		t.Fatalf("after a failed first load the cask's state is not known, got:\n%s", got)
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelCasks, Items: []string{"app"}, Casks: []brew.Cask{{Name: "app"}}}))
	m = updateModel(m, failed)
	if got := ansi.Strip(m.renderUses("app", 80)); !namedRow(got, "✔", "app") {
		t.Fatalf("a failed refresh should keep the last list's marks, got:\n%s", got)
	}
}
