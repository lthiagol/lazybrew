package gui

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/style"
)

// healthCardLines is the Health card's body at inner cells, one string a line, each
// without the blank cell the card starts it with.
func healthCardLines(m *Model, inner int) []string {
	_, body := m.healthCard(inner)
	var out []string
	for _, line := range strings.Split(ansi.Strip(body.text(0)), "\n") {
		out = append(out, strings.TrimPrefix(line, " "))
	}
	return out
}

// setAllChecks gives each of the four checks a result: Missing 3 formulae, Vulns
// none found, Cleanup 8.6MB to free, Unused 2 formulae.
func setAllChecks(m *Model) {
	m.tabContent[tabKey(PanelStatus, statusMissingTab, statusItemName)] = "missing content"
	m.missing = missingRead{count: 3}
	m.vulns = vulnsState{status: vulnsDone, report: brew.VulnReport{Parsed: true, Checked: 5, Complete: true}}
	m.previews.cleanup = &brew.CleanupPreview{Items: []brew.CleanupItem{{Path: "/x", Size: "8.6MB", Bytes: 9000000}}, Total: "8.6MB"}
	m.previews.unused = &brew.AutoremovePreview{Formulae: []string{"wget", "jq"}}
}

// healthCheckModel is the landed dashboard at w by h with mouse on, and the doctor
// run answered with no warnings. Its Health card shows the status line only.
func healthCheckModel(t *testing.T, w, h int) *Model {
	t.Helper()
	m := dashOpenModel(t, w, h, 3)
	m.doctorLast, m.doctorPending = &doctorRun{}, false
	return m
}

// TestHealthChecksNoneRunLeavesTheCardAsItWas: with no check run there is no check
// line, and the card's body is the status line it was before.
func TestHealthChecksNoneRunLeavesTheCardAsItWas(t *testing.T) {
	m := healthCheckModel(t, 160, 45)
	if lines, targets := m.healthChecks(40); lines != nil || targets != nil {
		t.Fatalf("with no check run healthChecks = %q, want none", lines)
	}
	want := strings.Split(ansi.Strip(m.healthBody(40)), "\n")
	if got := healthCardLines(m, 40); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("the card body = %q, want the status line %q", got, want)
	}
	if got := healthCardLines(m, 40); len(got) != 1 || got[0] != "press d to run doctor" {
		t.Fatalf("the card body = %q, want only %q", got, "press d to run doctor")
	}
}

// TestHealthCheckLinesAreExact: each state of each check draws its one line, in its
// exact words, and a state with no result draws no line.
func TestHealthCheckLinesAreExact(t *testing.T) {
	ok, warn, errIcon := style.UnicodeIcons.OK, style.UnicodeIcons.Warn, style.UnicodeIcons.Error
	missingKey := tabKey(PanelStatus, statusMissingTab, statusItemName)
	cases := []struct {
		name  string
		setup func(m *Model)
		want  string // the check's line; "" when it has none
	}{
		{"Missing formulae", func(m *Model) {
			m.tabContent[missingKey], m.missing = "x", missingRead{count: 2}
		}, "Missing:  2 formulae"},
		{"Missing none", func(m *Model) {
			m.tabContent[missingKey], m.missing = "x", missingRead{count: 0}
		}, "Missing:  " + ok + " none"},
		{"Missing failed", func(m *Model) {
			m.tabContent[missingKey], m.missing = "Error: x", missingRead{failed: true}
		}, "Missing:  " + warn + " check failed"},
		{"Missing tab cleared", func(m *Model) {
			m.missing = missingRead{count: 2}
		}, ""},
		{"Vulns checking", func(m *Model) {
			m.vulns = vulnsState{status: vulnsRunning}
		}, "Vulns:  checking"},
		{"Vulns failed", func(m *Model) {
			m.vulns = vulnsState{status: vulnsFailed, err: errors.New("boom")}
		}, "Vulns:  " + warn + " check failed"},
		{"Vulns not run", func(m *Model) {}, ""},
		{"Vulns none found", func(m *Model) {
			m.vulns = vulnsState{status: vulnsDone, report: brew.VulnReport{Parsed: true, Checked: 3}}
		}, "Vulns:  " + ok + " none found"},
		{"Vulns none found, scan incomplete", func(m *Model) {
			m.vulns = vulnsState{status: vulnsDone, report: brew.VulnReport{Parsed: true, Checked: 3,
				UnscannedFormulae: map[string]json.RawMessage{"x": nil}}}
		}, "Vulns:  " + warn + " none found, scan incomplete"},
		{"Vulns none found, outdated scan", func(m *Model) {
			m.vulns = vulnsState{status: vulnsDone, stale: true, report: brew.VulnReport{Parsed: true, Checked: 3}}
		}, "Vulns:  " + warn + " none found, outdated scan"},
		{"Vulns packages, a high severity", func(m *Model) {
			m.vulns = vulnsState{status: vulnsDone, report: brew.VulnReport{Parsed: true, Checked: 5, Findings: []brew.VulnFinding{
				{Formula: "a", Vulnerabilities: []brew.Vulnerability{{ID: "A", Severity: "HIGH"}}},
				{Formula: "b", Vulnerabilities: []brew.Vulnerability{{ID: "B", Severity: "LOW"}}},
				{Formula: "c", Vulnerabilities: []brew.Vulnerability{{ID: "C", Severity: "MEDIUM"}}},
			}}}
		}, "Vulns:  " + errIcon + " 3 packages"},
		{"Vulns packages, a medium severity", func(m *Model) {
			m.vulns = vulnsState{status: vulnsDone, report: brew.VulnReport{Parsed: true, Checked: 5, Findings: []brew.VulnFinding{
				{Formula: "a", Vulnerabilities: []brew.Vulnerability{{ID: "A", Severity: "MEDIUM"}}},
				{Formula: "b", Vulnerabilities: []brew.Vulnerability{{ID: "B", Severity: "LOW"}}},
			}}}
		}, "Vulns:  " + warn + " 2 packages"},
		{"Vulns unparsed report", func(m *Model) {
			m.vulns = vulnsState{status: vulnsDone, report: brew.VulnReport{Text: "brew's text"}}
		}, "Vulns:  see the Vulns tab"},
		{"Cleanup total", func(m *Model) {
			m.previews.cleanup = &brew.CleanupPreview{Items: []brew.CleanupItem{{Path: "/x", Size: "8.6MB"}}, Total: "8.6MB"}
		}, "Cleanup:  8.6MB to free"},
		{"Cleanup items without a total", func(m *Model) {
			m.previews.cleanup = &brew.CleanupPreview{Items: []brew.CleanupItem{{Path: "/x"}, {Path: "/y"}}}
		}, "Cleanup:  2 items"},
		{"Cleanup nothing", func(m *Model) {
			m.previews.cleanup = &brew.CleanupPreview{}
		}, "Cleanup:  " + ok + " nothing to clean"},
		{"Cleanup only unused formulae", func(m *Model) {
			m.previews.cleanup = &brew.CleanupPreview{Unused: []string{"wget", "jq"}}
		}, "Cleanup:  2 unused formulae"},
		{"Cleanup raw only", func(m *Model) {
			m.previews.cleanup = &brew.CleanupPreview{Raw: []string{"something brew said"}}
		}, "Cleanup:  see the Cleanup tab"},
		{"Cleanup failed", func(m *Model) {
			m.previews.cleanupErr = errors.New("boom")
		}, "Cleanup:  " + warn + " check failed"},
		{"Cleanup not read", func(m *Model) {}, ""},
		{"Unused formulae", func(m *Model) {
			m.previews.unused = &brew.AutoremovePreview{Formulae: []string{"wget", "jq"}}
		}, "Unused:  2 formulae"},
		{"Unused none", func(m *Model) {
			m.previews.unused = &brew.AutoremovePreview{}
		}, "Unused:  " + ok + " none"},
		{"Unused raw only", func(m *Model) {
			m.previews.unused = &brew.AutoremovePreview{Raw: []string{"something brew said"}}
		}, "Unused:  see the Unused tab"},
		{"Unused failed", func(m *Model) {
			m.previews.unusedErr = errors.New("boom")
		}, "Unused:  " + warn + " check failed"},
		{"Unused not read", func(m *Model) {}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := healthCheckModel(t, 160, 45)
			m.status.Doctor = knownCount{}
			c.setup(m)
			lines := healthCardLines(m, 40)
			want := []string{"press d to run doctor"}
			if c.want != "" {
				want = append(want, c.want)
			}
			if strings.Join(lines, "\n") != strings.Join(want, "\n") {
				t.Fatalf("the card body = %q, want %q", lines, want)
			}
		})
	}
}

// TestHealthCheckLinesAllFourInOrder: with every check run the lines come in the order
// Missing, Vulns, Cleanup, Unused, under the status line, with the labels aligned.
func TestHealthCheckLinesAllFourInOrder(t *testing.T) {
	m := healthCheckModel(t, 160, 45)
	setAllChecks(m)
	want := []string{
		"press d to run doctor",
		"Missing:  3 formulae",
		"Vulns:    " + style.UnicodeIcons.OK + " none found",
		"Cleanup:  8.6MB to free",
		"Unused:   2 formulae",
	}
	if got := healthCardLines(m, 40); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the card body = %q, want %q", got, want)
	}
}

// TestHealthCheckLinesFollowTheProblemsAndPrecedeTheWarnings: with a run that lists
// its warnings, the Problems come first, then the check lines, then the titles.
func TestHealthCheckLinesFollowTheProblemsAndPrecedeTheWarnings(t *testing.T) {
	m := healthCheckModel(t, 160, 45)
	m.status.Doctor = knownCount{N: 2, Known: true}
	m.status.Problems = []string{"⚠ taps: timed out"}
	m.doctorLast = &doctorRun{warnings: []brew.DoctorWarning{{Title: "one"}, {Title: "two"}}}
	m.tabContent[tabKey(PanelStatus, statusMissingTab, statusItemName)] = "missing content"
	m.missing = missingRead{count: 3}
	want := []string{"⚠ taps: timed out", "Missing:  3 formulae", "⚠ one", "⚠ two"}
	if got := healthCardLines(m, 40); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the card body = %q, want %q", got, want)
	}
}

// TestHealthCheckLineTargetsAreByPosition: a check line opens its tab, and so do the
// rows it wraps to; a Problem whose text reads "Missing:" still opens Doctor.
func TestHealthCheckLineTargetsAreByPosition(t *testing.T) {
	m := healthCheckModel(t, 160, 45)
	setAllChecks(m)
	m.vulns.report.UnscannedFormulae = map[string]json.RawMessage{"x": nil}
	m.vulns.stale = true
	m.status.Problems = []string{"Missing: wget is not installed, and it is needed"}
	_, body := m.healthCard(30)
	doctor := statusTarget(statusDoctorTab)
	want := []dashTarget{
		doctor, // the status line
		doctor, // the Problem, wrapped to two rows
		doctor,
		statusTarget(statusMissingTab),
		statusTarget(statusVulnsTab), // the Vulns line, wrapped to three rows
		statusTarget(statusVulnsTab),
		statusTarget(statusVulnsTab),
		statusTarget(statusCleanupTab),
		statusTarget(statusUnusedTab),
	}
	lines := strings.Split(ansi.Strip(body.text(0)), "\n")
	if len(body.head) != len(want) {
		t.Fatalf("the card has %d head rows, want %d:\n%s", len(body.head), len(want), strings.Join(lines, "\n"))
	}
	for k, w := range want {
		if got := body.lineTarget(k, 0, doctor); got != w {
			t.Errorf("row %d %q opens %+v, want %+v", k, lines[k], got, w)
		}
	}
}

// TestHealthCheckLinesOpenTheirTabsOnScreen: at each size, scrolled or not, a click
// on a check's line opens its tab, and on the Health border still opens Doctor.
func TestHealthCheckLinesOpenTheirTabsOnScreen(t *testing.T) {
	checks := []struct {
		text string
		tab  int
	}{
		{"3 formulae", statusMissingTab},
		{"none found", statusVulnsTab},
		{"8.6MB to free", statusCleanupTab},
		{"2 formulae", statusUnusedTab},
	}
	seen := map[string]bool{}
	for _, size := range []struct{ w, h int }{{160, 45}, {120, 30}, {80, 24}} {
		for _, notches := range []int{0, 1, 2, 3, toEnd} {
			base := healthCheckModel(t, size.w, size.h)
			setAllChecks(base)
			screen := scrollMain(base, notches)
			for _, c := range checks {
				if _, _, ok := mainCellOK(screen, c.text); !ok {
					continue
				}
				seen[c.text] = true
				m := healthCheckModel(t, size.w, size.h)
				setAllChecks(m)
				m = scrollMain(m, notches)
				got := clickMain(t, m, c.text)
				if got.activePanel != PanelStatus || got.activeTab != c.tab {
					t.Errorf("%dx%d after %d notches: a click on %q showed panel %v tab %d, want tab %d",
						size.w, size.h, notches, c.text, got.activePanel, got.activeTab, c.tab)
				}
			}
			if _, _, ok := mainCellOK(screen, "─ Health ─"); ok {
				m := healthCheckModel(t, size.w, size.h)
				setAllChecks(m)
				m = scrollMain(m, notches)
				if got := clickMain(t, m, "─ Health ─"); got.activeTab != statusDoctorTab {
					t.Errorf("%dx%d after %d notches: a click on the Health border showed tab %d, want Doctor",
						size.w, size.h, notches, got.activeTab)
				}
			}
		}
	}
	for _, c := range checks {
		if !seen[c.text] {
			t.Errorf("%q is never on the screen at any size", c.text)
		}
	}
}

// TestHealthCheckProblemOpensDoctor: a click on a Problem whose text reads "Missing:"
// opens Doctor, not Missing.
func TestHealthCheckProblemOpensDoctor(t *testing.T) {
	m := healthCheckModel(t, 160, 45)
	setAllChecks(m)
	m.status.Problems = []string{"Missing: wget is not installed"}
	got := clickMain(t, m, "Missing: wget")
	if got.activeTab != statusDoctorTab {
		t.Errorf("a click on the Problem showed tab %d, want Doctor", got.activeTab)
	}
}

// TestHealthCheckLineOpensItsTabWithoutARead: a result that is there is shown as it
// is: opening the tab from its line starts no read and enqueues nothing.
func TestHealthCheckLineOpensItsTabWithoutARead(t *testing.T) {
	missingKey := tabKey(PanelStatus, statusMissingTab, statusItemName)
	m := healthCheckModel(t, 160, 45)
	setAllChecks(m)
	cleanup, unused := m.previews.cleanup, m.previews.unused

	got := clickMain(t, m, "3 formulae")
	if got.activeTab != statusMissingTab || got.tabContent[missingKey] != "missing content" {
		t.Fatalf("a click on the Missing line showed tab %d with %q, want the Missing tab kept", got.activeTab, got.tabContent[missingKey])
	}
	if _, pending := got.tabFetching[missingKey]; pending {
		t.Errorf("a click on the Missing line started a read")
	}

	got = clickMain(t, m, "8.6MB to free")
	if got.activeTab != statusCleanupTab || got.previews.cleanup != cleanup || got.previews.cleanupFetching {
		t.Errorf("a click on the Cleanup line changed the preview or started a read: tab %d fetching %v",
			got.activeTab, got.previews.cleanupFetching)
	}

	got = clickMain(t, m, "2 formulae")
	if got.activeTab != statusUnusedTab || got.previews.unused != unused || got.previews.unusedFetching {
		t.Errorf("a click on the Unused line changed the preview or started a read: tab %d fetching %v",
			got.activeTab, got.previews.unusedFetching)
	}

	got = clickMain(t, m, "none found")
	if got.activeTab != statusVulnsTab || got.vulns.status != vulnsDone {
		t.Errorf("a click on the Vulns line showed tab %d with the check %v, want the Vulns tab with its result",
			got.activeTab, got.vulns.status)
	}
	for _, g := range []*Model{got, m} {
		if n := len(g.tasks.Unfinished()); n != 0 {
			t.Errorf("a click on a check line enqueued %d tasks", n)
		}
	}
}

// TestMissingLineCountsFormulaeFromTheRead: the Missing read lands its count of
// formulae with something missing, each counted once, and a failed read says so.
func TestMissingLineCountsFormulaeFromTheRead(t *testing.T) {
	calls := 0
	m := loadedStatus(160, 45)
	m.client = brew.NewClient(missingRunner("openssl@3: ca-certificates\nopenssl@3: zlib\nnode: icu4c\n", &brew.BrewExitError{Command: "missing", ExitCode: 1}, &calls))
	m = pressStatus(m, "m")
	if m.activeTab != statusMissingTab {
		t.Fatalf("m showed tab %d, want the Missing tab", m.activeTab)
	}
	if got := healthCardLines(m, 40); !containsLine(got, "Missing:  2 formulae") {
		t.Fatalf("the card body = %q, want the Missing line for 2 formulae", got)
	}

	m.client = brew.NewClient(missingRunner("", &brew.BrewExitError{Command: "missing", ExitCode: 2}, &calls))
	m = pressStatus(m, "m")
	if got := healthCardLines(m, 40); !containsLine(got, "Missing:  "+style.UnicodeIcons.Warn+" check failed") {
		t.Fatalf("after a failed read the card body = %q, want the Missing check failed", got)
	}
}

// containsLine is whether one of lines is want.
func containsLine(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}

// TestHealthCheckLinesHideAfterARefresh: a refresh clears the tabs' reads, so the
// Missing, Cleanup and Unused lines go. The Vulns check is not a tab's read and stays.
func TestHealthCheckLinesHideAfterARefresh(t *testing.T) {
	m := healthCheckModel(t, 160, 45)
	setAllChecks(m)
	m.clearTabContent()
	want := []string{"press d to run doctor", "Vulns:  " + style.UnicodeIcons.OK + " none found"}
	if got := healthCardLines(m, 40); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("after a refresh the card body = %q, want %q", got, want)
	}
}

// TestHealthCheckLinesAreInTheCopy: a copy (y) holds every check line whole.
func TestHealthCheckLinesAreInTheCopy(t *testing.T) {
	m := healthCheckModel(t, 120, 40)
	setAllChecks(m)
	text := m.copyText()
	for _, want := range []string{"Missing:  3 formulae", "Vulns:    " + style.UnicodeIcons.OK + " none found",
		"Cleanup:  8.6MB to free", "Unused:   2 formulae"} {
		if !strings.Contains(text, want) {
			t.Errorf("the copy lacks %q:\n%s", want, text)
		}
	}
}

// TestDashboardWithChecksFillsAndScrolls: with every check drawn, each row of the
// dashboard is the content width, and scrolling to the end shows the bottom of Taps.
func TestDashboardWithChecksFillsAndScrolls(t *testing.T) {
	for _, size := range []struct{ w, h int }{{80, 24}, {120, 30}, {160, 45}} {
		m := healthCheckModel(t, size.w, size.h)
		setAllChecks(m)
		m.vulns.stale = true
		l := m.screenLayout()
		cw := contentWidthIn(l)
		h := m.scrollRows(l.contentH)
		full := strings.Split(ansi.Strip(m.renderContent(cw, h)), "\n")
		for i, line := range full {
			if got := ansi.StringWidth(line); got != cw {
				t.Fatalf("%dx%d: row %d is %d cells, want %d: %q", size.w, size.h, i, got, cw, line)
			}
		}
		scrolled := m.scrollContentTo(m.contentLast())
		window := strings.Split(ansi.Strip(scrolled.scrolledContent(cw, h)), "\n")
		if got, want := strings.TrimRight(window[len(window)-1], " "), strings.TrimRight(full[len(full)-1], " "); got != want {
			t.Fatalf("%dx%d: scrolled to the end, the last row is %q, want the bottom of Taps %q", size.w, size.h, got, want)
		}
		if !strings.Contains(window[len(window)-1], "╯") {
			t.Fatalf("%dx%d: the last row should be a card's bottom border, got %q", size.w, size.h, window[len(window)-1])
		}
	}
}

// TestHealthCheckLinesLeaveTheWarningsTheirRows: on one column the check lines come on
// top of the rows a card may take, so two doctor warnings stay on screen.
func TestHealthCheckLinesLeaveTheWarningsTheirRows(t *testing.T) {
	m := healthCheckModel(t, 80, 24)
	m.doctorLast = &doctorRun{warnings: []brew.DoctorWarning{{Title: "first warning"}, {Title: "second warning"}}}
	m.status.Doctor = knownCount{N: 2, Known: true}
	setAllChecks(m)
	got := ansi.Strip(m.renderDashboard(contentWidthIn(m.screenLayout()), 14))
	for _, want := range []string{"Missing:", "Unused:", "first warning", "second warning"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q on the stacked dashboard:\n%s", want, got)
		}
	}
}

// TestMissingCountIsTheMissingReadsOwn: another Status tab's read leaves it alone.
func TestMissingCountIsTheMissingReadsOwn(t *testing.T) {
	m := healthCheckModel(t, 160, 45)
	key := tabKey(PanelStatus, statusConfigTab, statusItemName)
	m.missing, m.tabFetching[key] = missingRead{count: 3}, 1
	m = updateModel(m, landed(m, TabContentMsg{PanelID: PanelStatus, TabIndex: statusConfigTab, ItemName: statusItemName, Content: "config"}))
	if m.tabContent[key] != "config" {
		t.Fatal("the Config read did not land")
	}
	if m.missing.count != 3 {
		t.Errorf("the Missing count is %d after a Config read, want 3", m.missing.count)
	}
}

// TestMissingLineWarnsInItsColour: the count has no icon, so its colour says it.
func TestMissingLineWarnsInItsColour(t *testing.T) {
	m := healthCheckModel(t, 160, 45)
	setAllChecks(m)
	if f, ok := m.missingCheck(); !ok || f.Role != style.WarningColor {
		t.Errorf("the Missing line's role is %v, want the warning colour", f.Role)
	}
}
