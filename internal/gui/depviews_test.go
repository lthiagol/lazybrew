package gui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/style"
)

// hasRow reports whether a row of out shows the icon before the name. A package
// row keeps its icon and name in separate table columns, so they are not one
// string.
func hasRow(out, icon, name string) bool {
	for _, line := range strings.Split(out, "\n") {
		if i := strings.Index(line, name); i >= 0 && strings.Contains(line[:i], icon) {
			return true
		}
	}
	return false
}

// formulaWithDeps opens the Formulae panel with bash selected, whose runtime
// dependency ncurses is installed and whose build dependency cmake is not.
func formulaWithDeps(t *testing.T) *Model {
	t.Helper()
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m = sendKey(m, "2")
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"bash", "ncurses"},
		Formulae: []brew.Formula{
			{Name: "bash", Version: "5.2", Dependencies: []string{"ncurses", "readline"}, BuildDeps: []string{"cmake"}},
			{Name: "ncurses", Version: "6.5"},
		}}))
	return m
}

// TestFormulaDepsShowInstalledState (v2-05 AC-02.1): each dependency row
// carries an installed or not-installed icon, under Runtime and Build headings.
func TestFormulaDepsShowInstalledState(t *testing.T) {
	m := formulaWithDeps(t)
	m = sendKey(m, "l")
	out := ansi.Strip(m.renderContent(70, 20))
	for _, want := range []string{"Runtime", "Build"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the Deps tab should show %q, got:\n%s", want, out)
		}
	}
	for _, row := range [][2]string{{"✔", "ncurses"}, {"○", "readline"}, {"○", "cmake"}} {
		if !hasRow(out, row[0], row[1]) {
			t.Fatalf("the Deps tab should show %s %s, got:\n%s", row[0], row[1], out)
		}
	}
	if hasRow(out, "✔", "readline") || hasRow(out, "○", "ncurses") {
		t.Fatalf("installed state is per package, got:\n%s", out)
	}
}

// TestDepIconsWaitForTheInstalledList: before the Formulae list has loaded,
// no dependency row claims to be installed or not.
func TestDepIconsWaitForTheInstalledList(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m = sendKey(m, "2")
	// The selected formula is on screen, but the installed list has not
	// loaded: the switch left the panel loading, so clear that too.
	p := m.panels[PanelFormulae]
	p.loading, p.loaded = false, false
	p.items = []string{"bash"}
	p.formulae = []brew.Formula{{Name: "bash", Dependencies: []string{"ncurses"}}}
	m = sendKey(m, "l")
	out := ansi.Strip(m.renderContent(70, 20))
	if strings.Contains(out, "✔") || strings.Contains(out, "○") {
		t.Fatalf("no icon should show until the installed list loads, got:\n%s", out)
	}
	if !strings.Contains(out, "ncurses") {
		t.Fatalf("the names should still show, got:\n%s", out)
	}
}

// TestDepIconsWriteTheStateWhenIconsAreOff: with show_icons off the state is
// spelled out after each name.
func TestDepIconsWriteTheStateWhenIconsAreOff(t *testing.T) {
	m := formulaWithDeps(t)
	m.icons = style.Icons{}
	m = sendKey(m, "l")
	out := ansi.Strip(m.renderContent(70, 20))
	if !strings.Contains(out, "ncurses (installed)") || !strings.Contains(out, "cmake (not installed)") {
		t.Fatalf("with icons off the state should be written out, got:\n%s", out)
	}
}

// TestCaskDepsGroupFormulaeCasksAndRequirements (v2-05 AC-02.2): the Deps tab
// of a cask lists the formulae, the casks and the requirements, and only the
// first two carry an installed icon.
func TestCaskDepsGroupFormulaeCasksAndRequirements(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m = sendKey(m, "3")
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"git"},
		Formulae: []brew.Formula{{Name: "git", Version: "2.50"}}}))
	m = sendKey(m, "3")
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelCasks, Items: []string{"gcloud-cli"},
		Casks: []brew.Cask{{
			Name:              "gcloud-cli",
			DependsOnFormulae: []string{"python@3.14"},
			DependsOnCasks:    []string{"docker"},
			Requirements:      []string{"macOS ≥ 13"},
		}}}))
	m = sendKey(m, "l")
	out := ansi.Strip(m.renderContent(70, 20))
	for _, want := range []string{"Formulae", "Casks", "Requirements", "macOS ≥ 13"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the cask Deps tab should show %q, got:\n%s", want, out)
		}
	}
	if !hasRow(out, "○", "python@3.14") || !hasRow(out, "○", "docker") {
		t.Fatalf("the cask Deps tab should show the formula and cask rows unlisted, got:\n%s", out)
	}
	if hasRow(out, "○", "macOS") || hasRow(out, "✔", "macOS") {
		t.Fatalf("a requirement is not a package and carries no icon, got:\n%s", out)
	}
}

func TestUsedByListsInstalledDependents(t *testing.T) {
	m := formulaWithDeps(t)
	m = sendKey(m, "l")
	m = sendKey(m, "l")
	m.tabContent[tabKey(PanelFormulae, formulaUsesTab, "bash")] = "ncurses\n"
	if out := ansi.Strip(m.renderContent(70, 20)); !hasRow(out, "✔", "ncurses") {
		t.Fatalf("the Used By tab should list the installed dependent, got:\n%s", out)
	}
	m.tabContent[tabKey(PanelFormulae, formulaUsesTab, "bash")] = noDependents
	if out := ansi.Strip(m.renderContent(70, 20)); !strings.Contains(out, noDependents) {
		t.Fatalf("the terminal state should read %q, got:\n%s", noDependents, out)
	}
}

// TestFilesCountAndStyleThePaths (v2-05 AC-02.3): the Files tab leads with the
// count and the directory the paths share, and each path draws its file name
// after its directory.
func TestFilesCountAndStyleThePaths(t *testing.T) {
	content := "/opt/homebrew/Cellar/bash/5.2/bin/bash\n/opt/homebrew/Cellar/bash/5.2/share/man/man1/bash.1\n"
	out := renderFiles(content, 70, false)
	plain := ansi.Strip(out)
	lines := strings.Split(plain, "\n")
	if lines[0] != "2 files in /opt/homebrew/Cellar/bash/5.2" {
		t.Fatalf("the first line should count the files and name their directory, got %q", lines[0])
	}
	if strings.TrimSpace(lines[1]) != "Path" {
		t.Fatalf("the table should head its paths, got %q", lines[1])
	}
	if strings.TrimSpace(lines[2]) != "bin/bash" {
		t.Fatalf("the path should be shown from the shared directory, got %q", lines[2])
	}
	if !strings.Contains(out, "\x1b[") {
		t.Fatal("the directory and the file name should be styled apart")
	}
	if got := ansi.Strip(renderFiles(noFilesInstalled, 70, false)); got != noFilesInstalled {
		t.Fatalf("an empty list should say %q, got %q", noFilesInstalled, got)
	}
}

// filesLines is the plain text of renderFiles, one entry per line, each cut
// of its trailing blanks.
func filesLines(content string, width int, full bool) []string {
	var out []string
	for _, line := range strings.Split(ansi.Strip(renderFiles(content, width, full)), "\n") {
		out = append(out, strings.TrimRight(line, " "))
	}
	return out
}

// TestFilesSharedDirectoryIsWholeSegments: the directory is the deepest one all
// the paths share, by whole segments. foo1 and foo2 share /a, not /a/foo.
func TestFilesSharedDirectoryIsWholeSegments(t *testing.T) {
	lines := filesLines("/a/foo1/x\n/a/foo2/y\n", 80, false)
	if lines[0] != "2 files in /a" {
		t.Fatalf("the count should name /a, got %q", lines[0])
	}
	if lines[2] != "foo1/x" || lines[3] != "foo2/y" {
		t.Fatalf("the rows should be relative to /a, got %q and %q", lines[2], lines[3])
	}
}

// TestFilesOnePathNamesItsDirectory: with one path the directory is that path's own.
func TestFilesOnePathNamesItsDirectory(t *testing.T) {
	lines := filesLines("/opt/x/bin/tool\n", 80, false)
	if lines[0] != "1 file in /opt/x/bin" || lines[2] != "tool" {
		t.Fatalf("one file should name its directory and show its name, got %q and %q", lines[0], lines[2])
	}
}

// TestFilesNoSharedDirectoryShowsWholePaths: paths that share only the root name
// no directory, so the count is plain and each path is whole.
func TestFilesNoSharedDirectoryShowsWholePaths(t *testing.T) {
	lines := filesLines("/x\n/y/z\n", 80, false)
	if lines[0] != "2 files" || lines[2] != "/x" || lines[3] != "/y/z" {
		t.Fatalf("with no shared directory the count is plain and the paths whole, got %q, %q, %q", lines[0], lines[2], lines[3])
	}
}

// TestFilesCopyKeepsAbsolutePaths: a copy keeps each absolute path whole and the
// plain count.
func TestFilesCopyKeepsAbsolutePaths(t *testing.T) {
	lines := filesLines("/opt/homebrew/Cellar/bash/5.2/bin/bash\n/opt/homebrew/Cellar/bash/5.2/share/man/man1/bash.1\n", 70, true)
	if lines[0] != "2 files" {
		t.Fatalf("a copy should keep the plain count, got %q", lines[0])
	}
	if lines[2] != "/opt/homebrew/Cellar/bash/5.2/bin/bash" || lines[3] != "/opt/homebrew/Cellar/bash/5.2/share/man/man1/bash.1" {
		t.Fatalf("a copy should keep the absolute paths, got %q and %q", lines[2], lines[3])
	}
}

// TestFilesLongPathsCutInTheMiddle: at 48 cells a long path keeps its file name,
// so two paths that differ only in the name draw two rows, none wider than 48.
func TestFilesLongPathsCutInTheMiddle(t *testing.T) {
	dir := "/home/linuxbrew/.linuxbrew/Cellar/abseil/20260815/include/absl/strings/internal"
	name := "str_format_internal_arg_handling_for_long_names"
	content := dir + "/" + name + "_one.h\n" + dir + "/" + name + "_two.h\n"
	lines := strings.Split(ansi.Strip(renderFiles(content, 48, false)), "\n")
	for _, line := range lines {
		if w := ansi.StringWidth(line); w > 48 {
			t.Fatalf("a line is %d cells wide, want at most 48: %q", w, line)
		}
	}
	if got := strings.TrimRight(lines[2], " "); !strings.HasPrefix(got, "str_format") || !strings.HasSuffix(got, "_one.h") {
		t.Fatalf("the first row should keep its start and its file name, got %q", got)
	}
	if got := strings.TrimRight(lines[3], " "); !strings.HasSuffix(got, "_two.h") {
		t.Fatalf("the second row should keep its file name, got %q", got)
	}
}

// TestSearchResultDependenciesCheckInstalled (v2-05 AC-02.1): a search result's
// dependencies read as Runtime and Build, each with its installed state.
func TestSearchResultDependenciesCheckInstalled(t *testing.T) {
	m := formulaWithDeps(t)
	m = sendKey(m, "7")
	m = updateModel(m, SearchInfoLoadedMsg{Content: `{"formulae":[{"name":"wget","versions":{"stable":"1.25"},` +
		`"dependencies":["ncurses"],"build_dependencies":["cmake"]}],"casks":[]}`})
	out := ansi.Strip(m.renderContent(70, 30))
	for _, want := range []string{"Dependencies:", "Runtime", "Build"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the search result should show %q, got:\n%s", want, out)
		}
	}
	if !hasRow(out, "✔", "ncurses") || !hasRow(out, "○", "cmake") {
		t.Fatalf("the search result should show ncurses installed and cmake not, got:\n%s", out)
	}
}

// tapFormulaeModel is a model on the Formulae tab of the tap anomalyco/tap, which
// names the given formulae, with the installed formulae loaded.
func tapFormulaeModel(t *testing.T, installed ...brew.Formula) *Model {
	t.Helper()
	m := newTestModel()
	m.icons = style.UnicodeIcons
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: formulaRowNames(installed), Formulae: installed}))
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelTaps, Items: []string{"anomalyco/tap"},
		Taps: []brew.Tap{{Name: "anomalyco/tap", Installed: true, FormulaNames: []string{"anomalyco/tap/foo", "anomalyco/tap/bar"}}}}))
	m.activePanel, m.activeTab = PanelTaps, tapFormulaeTab
	return m
}

// TestTapFormulaeShowTheShortName: a tap's Formulae rows show each name without
// the tap's own prefix, and no row repeats it.
func TestTapFormulaeShowTheShortName(t *testing.T) {
	m := tapFormulaeModel(t)
	out := ansi.Strip(m.renderContent(80, 20))
	if !namedRow(out, "○", "foo") || !namedRow(out, "○", "bar") {
		t.Fatalf("the tap's rows should show foo and bar, got:\n%s", out)
	}
	if strings.Contains(out, "anomalyco/tap/") {
		t.Fatalf("no row should repeat the tap's prefix, got:\n%s", out)
	}
}

// TestTapFormulaeCoreNamesakeIsNotInstalled: a core formula of the same short
// name does not mark the tap's row installed; the tap's own install does.
func TestTapFormulaeCoreNamesakeIsNotInstalled(t *testing.T) {
	core := tapFormulaeModel(t, brew.Formula{Name: "foo", FullName: "homebrew/core/foo", Version: "1.0"})
	out := ansi.Strip(core.renderContent(80, 20))
	if namedRow(out, "✔", "foo") || !namedRow(out, "○", "foo") {
		t.Fatalf("the core foo should not mark the tap's foo installed, got:\n%s", out)
	}

	tap := tapFormulaeModel(t, brew.Formula{Name: "foo", FullName: "anomalyco/tap/foo", Version: "1.0"})
	out = ansi.Strip(tap.renderContent(80, 20))
	if !namedRow(out, "✔", "foo") {
		t.Fatalf("the tap's own foo should mark its row installed, got:\n%s", out)
	}
}

// TestYCopiesFilesWithAbsolutePaths: y on the Files tab copies the count and each
// absolute path whole, not the directory-relative rows the screen shows.
func TestYCopiesFilesWithAbsolutePaths(t *testing.T) {
	m := filesTabModel(t, 3)
	copied := captureClipboard(m)
	m = sendKey(m, "y")
	if len(*copied) != 1 {
		t.Fatalf("y copied %d times, want 1", len(*copied))
	}
	lines := strings.Split((*copied)[0], "\n")
	if lines[0] != "3 files" {
		t.Fatalf("the copy should lead with the plain count, got %q", lines[0])
	}
	if !strings.Contains((*copied)[0], "/home/linuxbrew/.linuxbrew/Cellar/bash/5.2/share/file0000.txt") {
		t.Fatalf("the copy should hold the absolute paths, got:\n%s", (*copied)[0])
	}
}
