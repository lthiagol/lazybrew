package gui

import (
	"fmt"
	"path"
	"strings"

	"charm.land/lipgloss/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/style"
)

// The terminal states of the dependency and file tabs.
const (
	noDependencies   = "No dependencies"
	noDependents     = "No dependents"
	noFilesInstalled = "No files installed"
)

// depCheck is the installed list a dependency row is checked against.
type depCheck int

const (
	// depNone checks nothing: a requirement is not a package, so its row has
	// no installed icon.
	depNone depCheck = iota
	// depFormula checks the installed formulae.
	depFormula
	// depCask checks the installed casks.
	depCask
	// depPackage checks both, for names that can be either.
	depPackage
)

// depGroup is one heading and its names in a dependency list.
type depGroup struct {
	heading string
	names   []string
	check   depCheck
	// tap is the tap of the package that declares the names. A tap may name its
	// own packages without the tap (see findInstalled).
	tap string
}

// installedPkg is what a dependency table knows of an installed package: its
// installed version and description, both from the loaded lists.
type installedPkg struct {
	version, desc string
}

// installedList is the installed packages a check reads, by name: the list the
// panel built when its data landed. It returns nil when that list has not
// loaded, so no row claims an icon it cannot back up.
func (m Model) installedList(c depCheck) map[string]installedPkg {
	var p *panelData
	switch c {
	case depFormula:
		p = m.panels[PanelFormulae]
	case depCask:
		p = m.panels[PanelCasks]
	default:
		return nil
	}
	// A failed first load has no list either; a failed refresh keeps the last one.
	// A saved list is no answer: nothing beside the mark would say how old it is.
	if !p.loaded || p.saved() || (p.err != nil && p.fullItems() == nil) {
		return nil
	}
	return p.installed
}

// indexInstalled builds the installed list of a formulae or casks panel from its
// packages. It runs when the panel's data lands, and when the leaves filter
// narrows the formulae, so a render reads the list rather than building it.
func (p *panelData) indexInstalled() {
	switch p.id {
	case PanelFormulae:
		formulae := p.fullFormulae()
		p.installed = make(map[string]installedPkg, len(formulae))
		for _, f := range formulae {
			p.installed[f.Ref()] = installedPkg{version: f.Version, desc: f.Description}
		}
	case PanelCasks:
		casks := p.fullCasks()
		p.installed = make(map[string]installedPkg, len(casks))
		for _, c := range casks {
			p.installed[c.Ref()] = installedPkg{version: c.Version, desc: c.Description}
		}
	default:
		return
	}
	p.installedGen++
}

// renderDepGroups draws the groups as one table at most width cells wide: a
// header row, then each non-empty group's heading and its rows. It returns ""
// when every group is empty.
func (m Model) renderDepGroups(groups []depGroup, width int) string {
	var rows []tableRow
	for _, g := range groups {
		if len(g.names) == 0 {
			continue
		}
		if len(rows) > 0 {
			rows = append(rows, tableRow{})
		}
		if g.heading != "" {
			rows = append(rows, tableRow{heading: g.heading})
		}
		rows = append(rows, m.pkgRows(g.names, g.check, g.tap)...)
	}
	if len(rows) == 0 {
		return ""
	}
	return renderTable(m.pkgColumns(), rows, width)
}

// pkgColumns is the column set of a package table: the installed icon when
// icons are on, the name, then the installed version and the description. The
// description is the first to go when the table is narrow, then the version.
func (m Model) pkgColumns() []tableCol {
	cols := []tableCol{{head: ""}, {head: "Name"}, {head: "Version", drop: 1}, {head: "Description", drop: 2}}
	if m.iconsOff() {
		return cols[1:]
	}
	return cols
}

// iconsOff is whether the installed state is written out after each name, not
// drawn as an icon.
func (m Model) iconsOff() bool {
	return m.icons.Absent == ""
}

// pkgRows is one row per package name in a package table. The installed list
// is read once for the whole table, not once per row (v2-09 F-r1-03).
func (m Model) pkgRows(names []string, check depCheck, tap string) []tableRow {
	return m.pkgRowsShown(names, check, tap, "")
}

// pkgRowsShown is pkgRows, with each name shown without the prefix of shownTap
// and its "/". The lookup still uses the full name, so a core formula of the
// same short name does not mark a tap's row installed.
func (m Model) pkgRowsShown(names []string, check depCheck, tap, shownTap string) []tableRow {
	rows := make([]tableRow, 0, len(names))
	if check == depPackage {
		formulae, casks := m.installedList(depFormula), m.installedList(depCask)
		for _, name := range names {
			pkg, installed := findInstalled(formulae, name, tap)
			if !installed {
				pkg, installed = findInstalled(casks, name, tap)
			}
			// A name in neither list is not installed only once both have loaded.
			known := installed || (formulae != nil && casks != nil)
			rows = append(rows, m.pkgRow(shownName(name, shownTap), pkg, known, installed))
		}
		return rows
	}
	list := m.installedList(check)
	for _, name := range names {
		pkg, installed := findInstalled(list, name, tap)
		rows = append(rows, m.pkgRow(shownName(name, shownTap), pkg, list != nil, installed))
	}
	return rows
}

// shownName is name without the "tap/" prefix of its tap, when it has one.
func shownName(name, tap string) string {
	if tap == "" {
		return name
	}
	if rest, ok := strings.CutPrefix(name, tap+"/"); ok {
		return rest
	}
	return name
}

// findInstalled looks a name up in an installed list. A name without a tap that
// has no match is tried in tap, the third-party tap whose package declares it.
func findInstalled(list map[string]installedPkg, name, tap string) (installedPkg, bool) {
	name = brew.RefOf(name)
	pkg, ok := list[name]
	if !ok && tap != "" && !isOfficialTap(tap) && !strings.Contains(name, "/") {
		pkg, ok = list[tap+"/"+name]
	}
	return pkg, ok
}

// pkgRow is one package in a package table, its cells in the order pkgColumns
// gives. known is whether its state is known (the installed list has loaded).
// The state is an installed or not-installed icon, or the word after
// the name when icons are off. Version and description are empty when unknown.
func (m Model) pkgRow(name string, pkg installedPkg, known, installed bool) tableRow {
	var cells []string
	if m.iconsOff() {
		if known {
			word := "not installed"
			if installed {
				word = "installed"
			}
			name += " " + style.MutedText.Render("("+word+")")
		}
		cells = []string{name}
	} else {
		icon := ""
		if known {
			mark, role := m.icons.Absent, style.MutedColor
			if installed {
				mark, role = m.icons.Installed, style.SuccessColor
			}
			icon = lipgloss.NewStyle().Foreground(role).Render(mark)
		}
		cells = []string{icon, name}
	}
	return tableRow{cells: append(cells, pkg.version, pkg.desc)}
}

// formulaDepsView is the Deps tab of a formula: its runtime and build
// dependencies, each with its installed state.
func (m Model) formulaDepsView(f *brew.Formula, width int) string {
	view := m.renderDepGroups([]depGroup{
		{heading: "Runtime", names: f.Dependencies, check: depFormula},
		{heading: "Build", names: f.BuildDeps, check: depFormula, tap: f.Tap},
	}, width)
	if view == "" {
		return style.SubtleText.Render(noDependencies)
	}
	return view
}

// renderUses is the Used By tab: the installed formulae and casks that depend on
// the selected formula. The text can be older than the lists, so each row is
// checked against them like any other.
func (m Model) renderUses(content string, width int) string {
	if content == noDependents {
		return style.SubtleText.Render(content)
	}
	return m.renderDepGroups([]depGroup{{names: lines(content), check: depPackage}}, width)
}

// renderFiles is the Files tab: a count of the files `brew list` printed, then
// a table of their paths, each with its directory in the Muted role and its
// file name in Text. The count names the directory the paths share, and each
// path is shown from it, its directory cut to the width (cutDir). A copy (full) keeps
// the absolute paths whole.
func renderFiles(content string, width int, full bool) string {
	paths := lines(content)
	if content == noFilesInstalled || len(paths) == 0 {
		return style.SubtleText.Render(noFilesInstalled)
	}
	head := fmt.Sprintf("%d %s", len(paths), plural(len(paths), "file", "files"))
	dir := ""
	if !full {
		dir = sharedDir(paths)
	}
	if dir != "" {
		head += " in " + cutMiddle(dir, width-len(head)-len(" in "))
	}
	rows := make([]tableRow, 0, len(paths))
	for _, p := range paths {
		shown := p
		if !full {
			if dir != "" {
				shown = p[len(dir)+1:]
			}
			shown = cutDir(shown, width)
		}
		rows = append(rows, tableRow{cells: []string{styledPath(shown)}})
	}
	return style.SubtleText.Render(head) + "\n" + renderTable([]tableCol{{head: "Path"}}, rows, width)
}

// cutDir fits a path to w cells by cutting its directory in the middle, so the
// file name stays whole. A name that leaves no room for a directory is shown
// alone, cut in the middle when it is wider than w.
func cutDir(p string, w int) string {
	if len([]rune(p)) <= w {
		return p
	}
	dir, file := path.Split(p)
	room := w - len([]rune(file)) - 1
	switch {
	case dir == "" || room < 1:
		return cutMiddle(file, w)
	case room == 1:
		return "…/" + file
	}
	return cutMiddle(strings.TrimSuffix(dir, "/"), room) + "/" + file
}

// styledPath draws a path's directory in the Muted role and its file name in Text.
func styledPath(p string) string {
	dir, file := path.Split(p)
	return style.MutedText.Render(dir) + style.TextStyle.Render(file)
}

// sharedDir is the deepest directory that every path is in, compared by whole
// path segments: "/a/foo1/x" and "/a/foo2/y" share "/a", not "/a/foo". It is ""
// when they share none, and for one path it is that path's directory.
func sharedDir(paths []string) string {
	var shared []string
	for i, p := range paths {
		segs := strings.Split(p[:max(0, strings.LastIndex(p, "/"))], "/")
		if i == 0 {
			shared = segs
			continue
		}
		n := 0
		for n < len(shared) && n < len(segs) && shared[n] == segs[n] {
			n++
		}
		shared = shared[:n]
	}
	return strings.Join(shared, "/")
}

// lines is the non-empty, trimmed lines of a fetched list.
func lines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}
