package gui

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/style"
)

// landedDashboard is a model at w by h with the Status dashboard, Services, Taps
// and n outdated formulae landed live: a few rows in each list.
func landedDashboard(t *testing.T, w, h, n int) *Model {
	t.Helper()
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: w, Height: h})
	m.icons = style.UnicodeIcons
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, Summary: dashboardSummary(), Items: statusRows(dashboardSummary())}))
	m = updateModel(m, landed(m, landedTaps("acme/tools", "homebrew/core", "homebrew/cask")))
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices, Items: []string{"redis", "nginx", "mysql"}, Services: []brew.Service{
		{Name: "redis", Status: brew.ServiceStarted},
		{Name: "nginx", Status: brew.ServiceStopped},
		{Name: "mysql", Status: brew.ServiceError},
	}}))
	return updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Formulae: outdatedFormulae(n)}))
}

// outdatedFormulae is n outdated formulae, pkg00 and up, each 1.24 to 1.25.
func outdatedFormulae(n int) []brew.Formula {
	fs := make([]brew.Formula, 0, n)
	for i := 0; i < n; i++ {
		fs = append(fs, brew.Formula{Name: fmt.Sprintf("pkg%02d", i), Version: "1.24", NewVersion: "1.25", Outdated: true})
	}
	return fs
}

// terminalWidthFor is the terminal width at which the main content is cw cells.
func terminalWidthFor(t *testing.T, cw, h int) int {
	t.Helper()
	for w := cw; w < cw+200; w++ {
		m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: w, Height: h})
		if contentWidthIn(m.screenLayout()) == cw {
			return w
		}
	}
	t.Fatalf("no terminal width gives a %d-cell main content", cw)
	return 0
}

// TestDashboardFillsTheMainPane: at each main width and height the dashboard is
// exactly the pane: every row is the content width, the pane's last row is the
// bottom of Services and Taps, and nothing scrolls.
func TestDashboardFillsTheMainPane(t *testing.T) {
	for _, cw := range []int{100, 120, 160, 200} {
		for _, h := range []int{40, 60} {
			t.Run(fmt.Sprintf("%dcols_%drows", cw, h), func(t *testing.T) {
				m := landedDashboard(t, terminalWidthFor(t, cw, h), h, 3)
				l := m.screenLayout()
				rows := m.scrollRows(l.contentH)
				lines := strings.Split(ansi.Strip(m.renderContent(cw, rows)), "\n")
				if len(lines) != rows {
					t.Fatalf("the dashboard is %d rows, the pane is %d", len(lines), rows)
				}
				for i, line := range lines {
					if w := ansi.StringWidth(line); w != cw {
						t.Fatalf("row %d is %d cells, want %d: %q", i, w, cw, line)
					}
				}
				if last := lines[len(lines)-1]; strings.Count(last, "╰") != 2 || strings.Count(last, "╯") != 2 {
					t.Fatalf("the last row should be the bottom of Services and Taps, got %q", last)
				}
				if got := m.contentLast(); got != 0 {
					t.Fatalf("contentLast() = %d, want 0: the dashboard fills the pane", got)
				}
			})
		}
	}
}

// TestDashboardScrollsToTheBottomOfAShortScreen: on 80x24 and 120x24 every row is
// the content width, and scrolling to the end shows the bottom of Taps.
func TestDashboardScrollsToTheBottomOfAShortScreen(t *testing.T) {
	for _, w := range []int{80, 120} {
		m := landedDashboard(t, w, 24, 3)
		l := m.screenLayout()
		cw := contentWidthIn(l)
		h := m.scrollRows(l.contentH)
		full := strings.Split(ansi.Strip(m.renderContent(cw, h)), "\n")
		for i, line := range full {
			if got := ansi.StringWidth(line); got != cw {
				t.Fatalf("%d cols: row %d is %d cells, want %d: %q", w, i, got, cw, line)
			}
		}
		if len(full) <= h {
			t.Fatalf("%d cols x 24 rows: the dashboard is %d rows, should be taller than the %d-row pane", w, len(full), h)
		}
		scrolled := m.scrollContentTo(m.contentLast())
		window := strings.Split(ansi.Strip(scrolled.scrolledContent(cw, h)), "\n")
		if got, want := strings.TrimRight(window[len(window)-1], " "), strings.TrimRight(full[len(full)-1], " "); got != want {
			t.Fatalf("%d cols: scrolled to the end, the last row is %q, want the bottom of Taps %q", w, got, want)
		}
		if !strings.Contains(window[len(window)-1], "╯") {
			t.Fatalf("%d cols: the last row should be a card's bottom border, got %q", w, window[len(window)-1])
		}
	}
}

// TestSplitRowsSharesTheRows pins the sharing of the two stacked rows of a grid.
func TestSplitRowsSharesTheRows(t *testing.T) {
	cases := []struct {
		name         string
		total, a, b  int
		wantA, wantB int
	}{
		{"both fit, the rest split evenly", 40, 10, 12, 19, 21},
		{"a small keeps its want", 30, 3, 50, 5, 25},
		{"b small keeps its want", 30, 50, 4, 25, 5},
		{"both large split the rows in half", 30, 50, 40, 15, 15},
		{"odd rows go to b", 31, 50, 50, 15, 16},
		{"a short screen gives each the minimum", 6, 8, 9, 5, 5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, b := splitRows(c.total, c.a, c.b, minCardH, minCardH)
			if a != c.wantA || b != c.wantB {
				t.Fatalf("splitRows(%d, %d, %d) = %d, %d; want %d, %d", c.total, c.a, c.b, a, b, c.wantA, c.wantB)
			}
		})
	}
	// The parts always add up to the rows there are, and never less than a card.
	for total := 0; total < 60; total++ {
		for _, wants := range [][2]int{{0, 0}, {3, 70}, {70, 3}, {25, 25}, {12, 40}} {
			a, b := splitRows(total, wants[0], wants[1], minCardH, minCardH)
			if a+b != max(total, 2*minCardH) || a < minCardH || b < minCardH {
				t.Fatalf("splitRows(%d, %d, %d) = %d, %d: the parts must add up to max(total, %d) and be at least %d", total, wants[0], wants[1], a, b, 2*minCardH, minCardH)
			}
		}
	}
}

// TestSplitRowsKeepsEachLeast: a card is never under its least, whatever the other
// wants, and the total grows when both leasts do not fit.
func TestSplitRowsKeepsEachLeast(t *testing.T) {
	for _, c := range [][7]int{{30, 40, 40, 20, 5, 20, 10}, {30, 40, 40, 5, 20, 10, 20}, {30, 6, 40, 5, 28, 5, 28}, {10, 20, 20, 12, 9, 12, 9}} {
		if a, b := splitRows(c[0], c[1], c[2], c[3], c[4]); a != c[5] || b != c[6] {
			t.Errorf("splitRows%v = %d, %d, want %d, %d", c[:5], a, b, c[5], c[6])
		}
	}
}

// cardText is a card's label and its body in at most rows rows, without the blank
// cell each line starts with.
func cardText(draw func(int) (borderLabel, cardBody), inner, rows int) (borderLabel, string) {
	label, body := draw(inner)
	return label, strings.ReplaceAll(strings.TrimPrefix(body.text(rows), " "), "\n ", "\n")
}

// oneMore matches the row that says how many of a list's lines are left out.
var oneMore = regexp.MustCompile(`^… (\d+) more$`)

// TestOutdatedListSaysHowManyAreLeft: 40 outdated packages in a card of 12 rows
// show 11 and "… 29 more", the shown and the left out making 40.
func TestOutdatedListSaysHowManyAreLeft(t *testing.T) {
	m := landedDashboard(t, 120, 40, 40)
	_, body := cardText(m.outdatedCard, 34, 12)
	lines := strings.Split(ansi.Strip(body), "\n")
	if len(lines) != 12 {
		t.Fatalf("the card has %d rows, want 12: %q", len(lines), lines)
	}
	match := oneMore.FindStringSubmatch(lines[len(lines)-1])
	if match == nil {
		t.Fatalf("the last row should say how many are left, got %q", lines[len(lines)-1])
	}
	var left int
	fmt.Sscan(match[1], &left)
	shown := lines[:len(lines)-1]
	if left+len(shown) != 40 {
		t.Fatalf("%d shown and %d left, want 40 in all", len(shown), left)
	}
	for _, row := range shown {
		if !strings.Contains(row, "1.24 → 1.25") {
			t.Fatalf("a shown row lost its versions: %q", row)
		}
	}
}

// TestLongNamesAndTitlesTakeOneRow: a name or a warning title longer than the card
// is one row, cut with …, never wrapped.
func TestLongNamesAndTitlesTakeOneRow(t *testing.T) {
	long := strings.Repeat("x", 90)
	m := landedDashboard(t, 120, 40, 0)
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Formulae: []brew.Formula{{Name: long, Version: "1", NewVersion: "2", Outdated: true}}}))
	_, body := cardText(m.outdatedCard, 34, 0)
	// The name is cut; the full `1 → 2` gives way to the short `→ 2` first.
	if lines := strings.Split(ansi.Strip(body), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "…") || !strings.HasSuffix(lines[0], " → 2") || ansi.StringWidth(lines[0]) != 34 {
		t.Fatalf("a long name should take one 34-cell row cut with …, got %q", lines)
	}

	m.doctorPending = false
	m.doctorLast = &doctorRun{warnings: []brew.DoctorWarning{{Title: long}}}
	m.status.Doctor = knownCount{N: 1, Known: true}
	_, body = cardText(m.healthCard, 34, 0)
	if lines := strings.Split(ansi.Strip(body), "\n"); len(lines) != 1 || !strings.HasSuffix(strings.TrimSpace(lines[0]), "…") || ansi.StringWidth(lines[0]) > 34 {
		t.Fatalf("a long warning title should take one row cut with …, got %q", lines)
	}
}

// TestServicesListFailedFirstAndPanelUnchanged: the Services card lists failed
// services first, then running ones, then the rest, each in the panel's order; the
// panel's own slice keeps its order.
func TestServicesListFailedFirstAndPanelUnchanged(t *testing.T) {
	services := []brew.Service{
		{Name: "nginx", Status: brew.ServiceStopped},
		{Name: "redis", Status: brew.ServiceStarted},
		{Name: "mysql", Status: brew.ServiceError},
		{Name: "caddy", Status: brew.ServiceStarted},
		{Name: "tor", Status: brew.ServiceNone},
	}
	m := newTestModel()
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices, Items: []string{"nginx", "redis", "mysql", "caddy", "tor"}, Services: services}))
	_, body := cardText(m.servicesCard, 34, 0)
	var got []string
	for _, line := range strings.Split(ansi.Strip(body), "\n") {
		for _, name := range []string{"nginx", "redis", "mysql", "caddy", "tor"} {
			if strings.Contains(line, name) {
				got = append(got, name)
			}
		}
	}
	if want := "mysql redis caddy nginx tor"; strings.Join(got, " ") != want {
		t.Fatalf("Services order = %q, want %q", strings.Join(got, " "), want)
	}
	for i, s := range m.panels[PanelServices].services {
		if s.Name != services[i].Name {
			t.Fatalf("the panel's services were reordered: %d is %q, want %q", i, s.Name, services[i].Name)
		}
	}
}

// TestTapsListHasOnlyTheTaps: a trusted item under its tap is not a row of the
// Taps card.
func TestTapsListHasOnlyTheTaps(t *testing.T) {
	m := newTestModel()
	m.icons = style.UnicodeIcons
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelTaps,
		Taps:    []brew.Tap{{Name: "acme/tools"}, {Name: "homebrew/core", IsOfficial: true}},
		Trusted: []brew.TrustEntry{{Name: "acme/tools/x", Type: brew.TrustTypeFormula, Tap: "acme/tools"}},
	}))
	_, body := cardText(m.tapsCard, 34, 0)
	lines := strings.Split(ansi.Strip(body), "\n")
	if len(lines) != 2 || strings.Contains(body, "└") {
		t.Fatalf("the Taps card should list the two taps only, got %q", lines)
	}
}

// TestListCardsSayWhyTheyAreEmpty: a list with no rows says what state it is in,
// in the order the card checks them.
func TestListCardsSayWhyTheyAreEmpty(t *testing.T) {
	t.Run("read failed", func(t *testing.T) {
		m := newTestModel()
		m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Err: errors.New("brew outdated --json: boom\nsecond line")}))
		_, body := cardText(m.outdatedCard, 34, 0)
		words := strings.Join(strings.Fields(ansi.Strip(body)), " ")
		if words != "brew outdated --json: boom Press R to retry" {
			t.Fatalf("a failed read says its first line and how to retry, got %q", words)
		}
	})
	t.Run("landed and empty", func(t *testing.T) {
		m := newTestModel()
		m.icons = style.UnicodeIcons
		m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated}))
		m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices}))
		m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelTaps}))
		for name, card := range map[string]func(int) (borderLabel, cardBody){
			"Outdated": m.outdatedCard, "Services": m.servicesCard, "Taps": m.tapsCard,
		} {
			_, body := cardText(card, 34, 0)
			want := map[string]string{"Outdated": "✔ Everything is up to date", "Services": "No services", "Taps": "No taps"}[name]
			if got := ansi.Strip(body); got != want {
				t.Fatalf("%s landed empty: body %q, want %q", name, got, want)
			}
		}
	})
	t.Run("being read", func(t *testing.T) {
		m := newTestModel()
		m.panels[PanelOutdated].loading = true
		if _, body := cardText(m.outdatedCard, 34, 0); body != "" {
			t.Fatalf("a list being read draws no body, got %q", body)
		}
	})
	t.Run("not loaded", func(t *testing.T) {
		m := newTestModel()
		m.status = statusSummary{}
		if _, body := cardText(m.outdatedCard, 34, 0); !strings.Contains(body, "not loaded — press R") {
			t.Fatalf("an unloaded Outdated list says so, got %q", body)
		}
		if _, body := cardText(m.servicesCard, 34, 0); !strings.Contains(body, "not loaded") {
			t.Fatalf("an unloaded Services list says so, got %q", body)
		}
		if _, body := cardText(m.tapsCard, 34, 0); !strings.Contains(body, "not loaded") {
			t.Fatalf("an unloaded Taps list says so, got %q", body)
		}
	})
}

// TestSavedOutdatedListShowsItsAgeOrUpdating: after Status has landed live, a
// saved Outdated list's card says its age, or Updating while it is read; never a
// plain count.
func TestSavedOutdatedListShowsItsAgeOrUpdating(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	if !m.panels[PanelOutdated].saved() {
		t.Fatal("fixture: the Outdated list should be saved")
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, Summary: dashboardSummary(), Items: statusRows(dashboardSummary())}))
	label, _ := cardText(m.outdatedCard, 34, 0)
	if age := ansi.Strip(label.full); !strings.Contains(age, "ago") {
		t.Fatalf("a saved list's card should say its age, got %q", age)
	}
	m.panels[PanelOutdated].loading = true
	label, _ = cardText(m.outdatedCard, 34, 0)
	if word := ansi.Strip(label.full); !strings.HasPrefix(word, "Updating") {
		t.Fatalf("a saved list being read should say Updating, got %q", word)
	}
}

// TestHealthListsEachWarningTitle: with the run the count came from, Health lists
// its three titles; with a count and no run, it shows the count.
func TestHealthListsEachWarningTitle(t *testing.T) {
	m := newTestModel()
	m.icons = style.UnicodeIcons
	m.doctorPending = false
	m.status = statusSummary{Doctor: knownCount{N: 3, Known: true}}
	m.doctorLast = &doctorRun{warnings: []brew.DoctorWarning{{Title: "one"}, {Title: "two"}, {Title: "three"}}}
	label, body := cardText(m.healthCard, 34, 0)
	if got := strings.Join(strings.Split(ansi.Strip(body), "\n"), "|"); got != "⚠ one|⚠ two|⚠ three" {
		t.Fatalf("Health body = %q, want the three titles", got)
	}
	if got := ansi.Strip(label.full); got != "3 warnings" {
		t.Fatalf("Health label = %q, want %q", got, "3 warnings")
	}

	m.doctorLast = nil
	label, body = cardText(m.healthCard, 34, 0)
	if got := ansi.Strip(body); got != "⚠ 3 warnings" {
		t.Fatalf("with no matching run Health body = %q, want the count", got)
	}
	if got := ansi.Strip(label.full); got != "3 warnings" {
		t.Fatalf("Health label = %q, want %q", got, "3 warnings")
	}
}

// TestCopyHoldsEveryOutdatedPackage: a copy of the dashboard is one column, at most
// 100 cells wide, and holds all 40 outdated packages with no "… N more".
func TestCopyHoldsEveryOutdatedPackage(t *testing.T) {
	m := landedDashboard(t, 120, 40, 40)
	text := m.copyText()
	for i := 0; i < 40; i++ {
		if name := fmt.Sprintf("pkg%02d", i); !strings.Contains(text, name) {
			t.Fatalf("the copy lost %s:\n%s", name, text)
		}
	}
	if strings.Contains(text, "more") {
		t.Fatalf("the copy should list every row, got:\n%s", text)
	}
	for _, line := range strings.Split(text, "\n") {
		if w := ansi.StringWidth(line); w > dashboardCopyWidth {
			t.Fatalf("a copy row is %d cells, want at most %d: %q", w, dashboardCopyWidth, line)
		}
		if strings.Contains(line, "Homebrew") && strings.Contains(line, "Packages") {
			t.Fatalf("a copy is one column, got a row with two cards: %q", line)
		}
	}
}

// TestEveryCardHasABlankInsideItsBorders: the text of each card starts one cell in
// from its left border and leaves one before its right.
func TestEveryCardHasABlankInsideItsBorders(t *testing.T) {
	m := newTestModel()
	m.doctorPending = false
	m.status = statusSummary{Prefix: "/" + strings.Repeat("long/", 40), Doctor: knownCount{N: 1, Known: true},
		Formulae: knownCount{N: 3, Known: true}, Casks: knownCount{N: 1, Known: true}, Outdated: knownCount{Known: true}}
	m.doctorLast = &doctorRun{warnings: []brew.DoctorWarning{{Title: strings.Repeat("long ", 40)}}}
	for _, c := range m.dashCards() {
		for _, row := range strings.Split(ansi.Strip(cardBox(c, 50, 8)), "\n")[1:7] {
			if !strings.HasPrefix(row, "│ ") || !strings.HasSuffix(row, " │") {
				t.Errorf("%s: the row touches its border: %q", c.title, row)
			}
		}
	}
}

// TestHealthListsOnlyTheRunItCounts: the titles are listed when the last run is the
// one the count came from, else the count alone; the sources that failed come first.
func TestHealthListsOnlyTheRunItCounts(t *testing.T) {
	m := newTestModel()
	m.doctorPending = false
	m.status = statusSummary{Doctor: knownCount{N: 2, Known: true}, Problems: []string{"⚠ taps: timed out"}}
	m.doctorLast = &doctorRun{warnings: []brew.DoctorWarning{{Title: "Old title"}}}
	_, body := cardText(m.healthCard, 40, 0)
	if got := ansi.Strip(body); strings.Contains(got, "Old title") || !strings.Contains(got, "2 warnings") {
		t.Errorf("another run's titles are listed under a count of 2:\n%s", got)
	}
	m.doctorLast.warnings = append(m.doctorLast.warnings, brew.DoctorWarning{Title: "New title"})
	_, body = cardText(m.healthCard, 40, 0)
	lines := strings.Split(ansi.Strip(body), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "taps: timed out") || !strings.Contains(lines[2], "New title") {
		t.Errorf("Health = %q, want the failed source, then the two titles", lines)
	}
}

// TestShortScreenCutsNoErrorText: on a short screen the lines that say what failed
// are whole, the warnings keep a row, and the pane scrolls to all of it.
func TestShortScreenCutsNoErrorText(t *testing.T) {
	m := landedDashboard(t, 120, 24, 0)
	m.doctorPending = false
	long := strings.TrimSpace(strings.Repeat("some words of a long reason ", 5))
	m.status.Problems = []string{"⚠ taps: " + long + " END1", "⚠ services: " + long + " END2"}
	m.status.Doctor = knownCount{N: 3, Known: true}
	m.doctorLast = &doctorRun{warnings: []brew.DoctorWarning{{Title: "a"}, {Title: "b"}, {Title: "c"}}}
	m.panels[PanelServices].services, m.panels[PanelServices].items = nil, nil
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices, Err: errors.New(long)}))
	l := m.screenLayout()
	var seen strings.Builder
	for off := 0; off <= m.contentLast(); off++ {
		seen.WriteString(ansi.Strip(m.scrollContentTo(off).scrolledContent(contentWidthIn(l), m.scrollRows(l.contentH))))
	}
	for _, want := range []string{"END1", "END2", "… 3 more", "Press R to retry"} {
		if !strings.Contains(seen.String(), want) {
			t.Errorf("scrolling the dashboard never shows %q:\n%s", want, ansi.Strip(m.renderDashboard(contentWidthIn(l), 10)))
		}
	}
}

// TestCopySaysHowOldASavedListIs: a list still being read is copied with its age,
// also once the dashboard's own line has gone.
func TestCopySaysHowOldASavedListIs(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m = updateModel(m, statusLoaded())
	for _, id := range []PanelID{PanelOutdated, PanelTaps} {
		m.panels[id].loading = true
	}
	text := m.copyText()
	for _, title := range []string{"─ Outdated", "─ Taps"} {
		if frameRow(text, title, "2h ago") == "" {
			t.Errorf("the copied %s list does not say how old it is:\n%s", title, text)
		}
	}
}

// TestCopyHoldsWholeWarningTitles: a title longer than the copy's card wraps.
func TestCopyHoldsWholeWarningTitles(t *testing.T) {
	m := landedDashboard(t, 120, 40, 0)
	m.doctorPending = false
	m.status.Doctor = knownCount{N: 1, Known: true}
	m.doctorLast = &doctorRun{warnings: []brew.DoctorWarning{{Title: strings.Repeat("word ", 40) + "END"}}}
	if text := m.copyText(); !strings.Contains(text, "END") {
		t.Errorf("the copy cuts the title:\n%s", text)
	}
}

// TestOnlyShownRowsAreLaidOut: a frame costs what it shows, not what the list holds.
func TestOnlyShownRowsAreLaidOut(t *testing.T) {
	drawn := 0
	body := cardBody{head: []string{"x"}, n: 500, row: func(int) string { drawn++; return "row" }}
	if got := strings.Count(body.text(10), "\n") + 1; got != 10 || drawn != 8 {
		t.Errorf("a body of 501 rows cut to 10 has %d rows and laid out %d, want 10 and 8", got, drawn)
	}
}

// TestServicesLabel: the running count shows beside live rows only. While they are
// read again the label says so, and after a failed read it is the error mark.
func TestServicesLabel(t *testing.T) {
	m := landedDashboard(t, 120, 40, 0)
	p := m.panels[PanelServices]
	p.services = append(p.services, brew.Service{Name: "caddy", Status: brew.ServiceStarted})
	label := func() string { l, _ := m.servicesCard(40); return ansi.Strip(l.full) }
	if got := label(); got != "2 of 4 running" {
		t.Errorf("live services: the label is %q", got)
	}
	p.loading = true
	if got := label(); !strings.Contains(got, "Updating") {
		t.Errorf("services being read: the label is %q", got)
	}
	p.loading, p.err = false, errors.New("boom")
	if got := label(); got != "!" {
		t.Errorf("after a failed read the label is %q", got)
	}
}

// TestTapsLabelAndOutdatedCasks: Taps has its panel's label, and Outdated lists the
// casks after the formulae.
func TestTapsLabelAndOutdatedCasks(t *testing.T) {
	m := landedDashboard(t, 120, 40, 0)
	if l, _ := m.tapsCard(40); ansi.Strip(l.full) != "3" {
		t.Errorf("the Taps label is %q, want 3", ansi.Strip(l.full))
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Formulae: outdatedFormulae(1), Casks: []brew.Cask{{Name: "iterm2", Version: "3.5", NewVersion: "3.6"}}}))
	if _, body := cardText(m.outdatedCard, 40, 0); !strings.Contains(ansi.Strip(body), "iterm2") {
		t.Errorf("the outdated cask is not listed:\n%s", ansi.Strip(body))
	}
}

// TestNoOldTitlesWhileDoctorRuns: a run that is out may change the warnings.
func TestNoOldTitlesWhileDoctorRuns(t *testing.T) {
	m := newTestModel()
	m.doctorPending = true
	m.status.Doctor = knownCount{N: 1, Known: true}
	m.doctorLast = &doctorRun{warnings: []brew.DoctorWarning{{Title: "Old title"}}}
	if _, body := cardText(m.healthCard, 40, 0); strings.Contains(body, "Old title") {
		t.Errorf("the last run's titles show while doctor runs: %q", ansi.Strip(body))
	}
}

// TestSavedDashboardFillsThePane: its line takes one of the pane's rows.
func TestSavedDashboardFillsThePane(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 50)
	if got := m.contentLast(); got != 0 {
		t.Errorf("the saved dashboard scrolls %d rows, want 0", got)
	}
}

// TestStackedListsAreShort: one column at 80 columns cuts a list to five rows.
func TestStackedListsAreShort(t *testing.T) {
	out := ansi.Strip(landedDashboard(t, 80, 24, 40).renderDashboard(50, 16))
	if !strings.Contains(out, "… 36 more") || strings.Contains(out, "pkg04") {
		t.Errorf("a stacked list of 40 should show four and 36 more:\n%s", out)
	}
}

// TestCopyOfAnEmptySavedListSaysSo: a saved list that held nothing is not a blank
// card in a copy taken while it is read again.
func TestCopyOfAnEmptySavedListSaysSo(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m = updateModel(m, statusLoaded())
	out, taps := m.panels[PanelOutdated], m.panels[PanelTaps]
	out.formulae, out.casks, out.items, out.loading = nil, nil, nil, true
	taps.tapRows, taps.items, taps.loading = nil, nil, true
	text := m.copyText()
	for _, want := range []string{"Nothing outdated", "No taps"} {
		if !strings.Contains(text, want) {
			t.Errorf("the copy does not say %q:\n%s", want, text)
		}
	}
}
