package gui

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/presentation"
	"lazybrew/internal/gui/style"
)

func (m Model) renderSidebar() string {
	sw := sidebarWidth(m.cfg, m.width)
	heights := m.computeContentHeights()

	var boxes []string
	for i, p := range m.panels {
		active := i == int(m.activePanel)
		// The number is the jump key (1-7); the icon, when shown, is the
		// panel's own. The state or count sits in the border, so a box
		// too short for its body still shows it (Q-v2-small).
		title := borderTitle{
			full: strconv.Itoa(i+1) + " " + presentation.WithIcon(m.panelIcon(p.id), p.title),
			bare: strconv.Itoa(i+1) + " " + p.title,
		}
		// visibleRows is derived in the Update loop (syncVisibleRows);
		// rendering must not write model state (r1 finding 29, r2
		// finding NEW-8). Fall back to the layout computation for models
		// that have not seen a WindowSizeMsg yet, without assigning back.
		rows := p.visibleRows
		if rows <= 0 {
			rows = heights[i] - m.filterRows(p)
		}
		// The batch is a set of Outdated rows. Only that list draws its marks.
		var batch map[batchKey]bool
		if p.id == PanelOutdated {
			batch = m.batch.selected
		}
		body := p.renderSidebarContent(sw-2, rows, batch, m.icons, active)
		if line := m.filterLine(p); line != "" {
			body = line + "\n" + body
		}
		boxes = append(boxes, panel(title, m.sidebarLabel(p), body, sw, heights[i]+2, active))
	}

	return lipgloss.JoinVertical(lipgloss.Top, boxes...)
}

// sidebarLabel is the right-hand label of a sidebar box: the state while a
// fetch is pending or has failed, otherwise the item count (0 when empty).
// The Status box shows no count: its items are dashboard lines, not things
// that can be counted.
func (m Model) sidebarLabel(p *panelData) borderLabel {
	switch {
	case p.id == PanelSearch && p.loading:
		return borderLabel{full: m.busyText("Searching"), short: m.spinner.View()}
	case m.updating(p):
		return borderLabel{full: m.busyText("Updating"), short: m.spinner.View()}
	case p.saved():
		return savedLabel(p)
	case p.err != nil:
		badge := style.ErrorBadge.Render("!")
		return borderLabel{full: badge, short: badge}
	case !p.loaded:
		return borderLabel{
			full:  style.SubtleText.Render("not loaded"),
			short: style.MutedText.Render("–"),
		}
	case p.id == PanelStatus:
		return borderLabel{}
	case p.id == PanelTaps && p.trustUnknown:
		// The count gives way to the warning, a query or not: the rows carry no
		// trust word.
		return borderLabel{full: style.OutdatedBadge.Render(trustUnknownText), short: style.OutdatedBadge.Render("?")}
	case p.query != "" && p.canFilter():
		// The matches against the rows the query narrows.
		label := strconv.Itoa(p.itemCount()) + "/" + strconv.Itoa(p.totalRows())
		return borderLabel{full: style.SubtleText.Render(label), count: true}
	case p.itemCount() == 0:
		return borderLabel{full: style.SubtleText.Render("0"), count: true}
	default:
		return borderLabel{full: style.SubtleText.Render(strconv.Itoa(p.itemCount())), count: true}
	}
}

// renderMainPanelIn draws the main column to the layout l: the main panel box
// with the Log box stacked below it at the same width. The column is exactly
// l.mainW wide and l.bodyH rows tall.
func (m Model) renderMainPanelIn(l screenLayout) string {
	innerW := l.mainW - 2
	cw := contentWidthIn(l)

	// The title is the breadcrumb: the panel, then the tab.
	title := m.panels[m.activePanel].title
	if len(m.tabs) > 0 && m.activeTab < len(m.tabs) {
		title += " › " + m.tabs[m.activeTab].name
	}

	// The tab bar is cut to the box, not wrapped: a tab that does not fit is
	// cut, and the bar's trailing padding goes with it.
	tabBar := fitFrame(m.renderTabBar(cw), cw, m.tabBarRows())
	h := m.scrollRows(l.contentH)
	content := m.scrolledContent(cw, h)
	if head := m.contentHead(cw); head != "" {
		content = head + "\n" + content
	}
	body := fitFrame(lipgloss.NewStyle().PaddingLeft(mainPadX).Render(
		lipgloss.JoinVertical(lipgloss.Top, tabBar, content)), innerW, m.tabBarRows()+l.contentH)

	box := panelFoot(titled(title), borderLabel{}, body, m.mainKeysLine(l.mainW-5), l.mainW, l.mainH, true)
	if l.logH == 0 {
		return box
	}
	return lipgloss.JoinVertical(lipgloss.Top, box, m.renderCommandLogBox(l.mainW, l.logH))
}

// bottomBarRows is the height of the key-hint bar pinned under the body.
const bottomBarRows = 1

// mainPadX is the blank column either side of the main area's content and the
// Log box's, inside their borders, so text never touches the frame.
const mainPadX = 1

// contentWidthIn is the width the main content is laid out to for the layout
// l: the main box less its border and the padding either side. Every helper
// that cuts or wraps the main content uses it, so nothing overflows into the
// padding.
func contentWidthIn(l screenLayout) int {
	return max(1, l.mainW-2-2*mainPadX)
}

// screenLayout is the one geometry every frame is drawn to. Render, the
// C toggle and mouse hit-testing all read it, so a click lands on the row
// the frame drew. The body (sidebar and main column) fills every row above
// the bottom bar, and the main panel fills every column beside the sidebar.
type screenLayout struct {
	bodyH    int // rows above the bottom bar
	sideW    int // sidebar outer width
	mainW    int // main panel outer width; the Log box is the same width
	mainH    int // main panel outer height, borders included
	logH     int // Log box outer height; 0 when collapsed or too small to show
	contentH int // main content rows, below the tab bar
}

// bodyRows is the rows above the bottom bar, the body of the screen.
func (m Model) bodyRows() int {
	return max(0, m.height-headerRows-bottomBarRows)
}

func (m Model) screenLayout() screenLayout {
	bodyH := m.bodyRows()
	sideW := sidebarWidth(m.cfg, m.width)
	logH := m.logHeight(bodyH)
	mainH := bodyH - logH
	return screenLayout{
		bodyH:    bodyH,
		sideW:    sideW,
		mainW:    m.width - sideW,
		mainH:    mainH,
		logH:     logH,
		contentH: max(0, mainH-2-m.tabBarRows()),
	}
}

// Log box heights. The box is one body row when idle and empty, at most
// logIdleRows body rows when idle with lines, and a fifth of the body while a
// task runs. Each is outer height: border top and bottom included.
const (
	logEmptyH = 3
	logIdleH  = 7
)

// logHeight is the Log box's outer height in a body bodyH rows tall, 0 when it
// is collapsed or too small to show a body row. The height changes at once with
// the state; there is no animation.
func (m Model) logHeight(bodyH int) int {
	if m.logCollapsed {
		return 0
	}
	full := bodyH / 5
	var h int
	switch {
	case m.tasks.IsRunning():
		h = full
	case m.commandLog.Len() == 0:
		h = logEmptyH
	default:
		h = min(full, logIdleH)
	}
	// The Log box needs a border top and bottom plus one body row; below
	// three rows it cannot show a body, so it stays hidden.
	if h < 3 {
		return 0
	}
	return h
}

// tabBarRows is the height of the tab bar. The active tab draws a thick
// underline, so a tabbed panel uses two rows. A panel without tabs still
// keeps one blank row, so its content starts on the same row as the others.
func (m Model) tabBarRows() int {
	if len(m.tabs) == 0 {
		return 1
	}
	// renderTabBar draws the active tab's underline as its second row, so a
	// tab bar is always two rows. TestTabBarRowsMatchTheRender holds this.
	return 2
}

// fitBox sizes s to exactly w cells by h rows: long lines wrap, short ones
// pad, and rows past h are dropped. Every box is fitted before its border
// is added, so an overlong child cannot cut the border off.
func fitBox(s string, w, h int) string {
	return lipgloss.NewStyle().Width(w).Height(h).MaxHeight(h).Render(s)
}

// fitFrame sizes a whole frame to exactly w cells by h rows. Unlike fitBox
// it cuts lines past w instead of wrapping them, so no row can add another
// row to the frame.
func fitFrame(s string, w, h int) string {
	return fitBox(lipgloss.NewStyle().MaxWidth(w).Render(s), w, h)
}

// compose draws overlays on top of the base frame and returns the result at
// exactly w cells by h rows. Each overlay is a layer with a higher z than
// the one before it, so the order of the arguments is the stacking order.
// Cells no overlay covers are the base frame's own.
func compose(base string, w, h int, overlays ...*lipgloss.Layer) string {
	layers := []*lipgloss.Layer{lipgloss.NewLayer(base).Z(0)}
	for i, o := range overlays {
		layers = append(layers, o.Z(i+1))
	}
	canvas := lipgloss.NewCanvas(w, h)
	canvas.Compose(lipgloss.NewCompositor(layers...))
	return fitFrame(canvas.Render(), w, h)
}

// dimBackdrop mutes the base frame behind an open modal: every row but the
// last (the footer, which shows the modal's keys) is drawn in the muted role.
// Only the style changes; the text of every cell stays as it was. It is drawn
// at once: a fade through the frame's own colours would brighten the dim cells
// (the inactive borders are darker than the muted role) before they settle.
func dimBackdrop(base string) string {
	rows := strings.Split(base, "\n")
	muted := style.MutedText
	for i := 0; i < len(rows)-1; i++ {
		rows[i] = muted.Render(ansi.Strip(rows[i]))
	}
	return strings.Join(rows, "\n")
}

// bottomRightOrigin is where content goes to sit flush right with its last
// row on the last body row, just above the bottom bar. A toast stack sits
// there, so it never moves the layout.
func bottomRightOrigin(content string, w, h int) (x, y int) {
	x = max(0, w-lipgloss.Width(content))
	y = max(0, h-bottomBarRows-lipgloss.Height(content))
	return x, y
}

// centred places content in the middle of a w x h frame, drop rows higher up
// (an entrance that has not yet come down to its place).
func centred(content string, w, h, drop int) *lipgloss.Layer {
	x := max(0, (w-lipgloss.Width(content))/2)
	y := max(0, (h-lipgloss.Height(content))/2-drop)
	return lipgloss.NewLayer(content).X(x).Y(y)
}

// logBusy reports whether the log pane should use the Accent border.
func (m Model) logBusy() bool {
	return m.tasks.IsRunning() || m.opState != nil
}

// renderCommandLogBox draws the Log box. Its title is fixed; while a task
// runs, the label names the task.
func (m Model) renderCommandLogBox(width, height int) string {
	// height is the full vertical budget for the log section, border
	// included, so the body is two rows shorter than the box.
	bodyH := max(0, height-2)
	// The log text is padded one column either side, as the main area's is.
	bodyW := max(1, width-2-2*mainPadX)
	body := fitFrame(lipgloss.NewStyle().PaddingLeft(mainPadX).Render(
		m.commandLog.View(bodyW, bodyH)), width-2, bodyH)
	label := ""
	if m.logBusy() && m.opState != nil {
		label = style.SubtleText.Render(m.opState.Title)
	}
	return panel(titled("Log"), borderLabel{full: label}, body, width, height, m.logBusy())
}

// tabMarkerW is the width of the marker that stands at a side of the tab bar
// where tabs are cut off: ‹ on the left, › on the right.
const tabMarkerW = 1

// renderTabBar draws the tab bar in width cells: the names of the tabs the
// window shows (tabWindowIn), with its underline on the active tab. A width of
// zero or less draws every tab.
func (m Model) renderTabBar(width int) string {
	if len(m.tabs) == 0 {
		return ""
	}
	if x, w, moving := m.tabUnderlineSpan(); moving {
		return m.renderTabBarSliding(x, w, width)
	}
	first, last := m.tabWindowIn(width)
	return m.tabRow(first, last, false)
}

// tabWindowIn is the run of tabs the bar shows in width cells, as the half-open
// range [first, last). When every tab fits, or width is not positive, it is all
// of them. Otherwise it grows from the active tab, one tab at a time and
// alternately right and left, while the tabs and a marker for each cut side
// still fit. A tab that does not fit whole is not shown. The active tab is
// always shown; if it alone does not fit, the frame cuts it.
func (m Model) tabWindowIn(width int) (first, last int) {
	n := len(m.tabs)
	if width <= 0 || m.tabsWidth(0, n) <= width {
		return 0, n
	}
	fits := func(first, last int) bool {
		w := m.tabsWidth(first, last)
		if first > 0 {
			w += tabMarkerW
		}
		if last < n {
			w += tabMarkerW
		}
		return w <= width
	}
	first, last = m.activeTab, m.activeTab+1
	for grew := true; grew; {
		grew = false
		if last < n && fits(first, last+1) {
			last++
			grew = true
		}
		if first > 0 && fits(first-1, last) {
			first--
			grew = true
		}
	}
	return first, last
}

// tabsWidth is the width of the tabs first..last-1 drawn in a row, without
// markers.
func (m Model) tabsWidth(first, last int) int {
	gap := tabGap(m.activePanel)
	w := 0
	for _, tab := range m.tabs[first:last] {
		w += tabWidth(tab.name, gap)
	}
	return w
}

// tabRow draws the tabs first..last-1 as the names row of the bar, with a marker
// on each side that has tabs cut off. The active tab's underline is its own
// bottom border, unless sliding: then the caller draws the underline, and the
// active tab has no border.
func (m Model) tabRow(first, last int, sliding bool) string {
	gap := tabGap(m.activePanel)
	var blocks []string
	if first > 0 {
		blocks = append(blocks, style.MutedText.Render("‹"))
	}
	for i := first; i < last; i++ {
		name := tabLabel(m.tabs[i].name, gap)
		switch {
		case i != m.activeTab:
			blocks = append(blocks, style.TabInactive.Render(name))
		case sliding:
			blocks = append(blocks, style.TabActive.UnsetBorderBottom().Render(name))
		default:
			blocks = append(blocks, style.TabActive.Render(name))
		}
	}
	if last < len(m.tabs) {
		blocks = append(blocks, style.MutedText.Render("›"))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, blocks...)
}

// tabGap is the space drawn either side of a tab's name, inside the tab style's
// own one-cell padding. The Status bar has none: its five names fit the main
// pane at 80 columns only without it (F-r1-02). Every other bar keeps one.
func tabGap(p PanelID) int {
	if p == PanelStatus {
		return 0
	}
	return 1
}

// tabLabel is a tab's name as the bar draws it: the name with gap spaces
// either side.
func tabLabel(name string, gap int) string {
	pad := strings.Repeat(" ", gap)
	return pad + name + pad
}

// activeTabSpan is where the active tab's underline rests: its column from the
// left of the tab bar, and its width. The underline spans the tab's padding
// too, as the tab's bottom border does.
func (m Model) activeTabSpan() (x, w int) {
	gap := tabGap(m.activePanel)
	for i, tab := range m.tabs {
		if i == m.activeTab {
			return x, tabWidth(tab.name, gap)
		}
		x += tabWidth(tab.name, gap)
	}
	return 0, 0
}

// tabWidth is the width of a tab drawn with its name: the name, gap spaces
// either side, and the style's one-cell padding either side.
// TestTabWidthMatchesTheRender holds it to the rendered tab.
func tabWidth(name string, gap int) int {
	return lipgloss.Width(name) + 2*gap + 2
}

// renderTabBarSliding draws the tab bar in width cells while the underline is on
// its way to the active tab: the names row, then a row with the underline at x,
// w cells wide. The underline is drawn only where the window shows it, so a
// column the window cuts is not drawn. At rest the same geometry draws exactly
// what renderTabBar draws.
func (m Model) renderTabBarSliding(x, w float64, width int) string {
	first, last := m.tabWindowIn(width)
	row := m.tabRow(first, last, true)
	// vx and vw are the shown tabs' span in the full row. The row's left marker,
	// when there is one, comes before the first shown tab.
	vx := m.tabsWidth(0, first)
	vw := m.tabsWidth(first, last)
	offset := 0
	if first > 0 {
		offset = tabMarkerW
	}
	left := min(max(int(math.Round(x)), vx), vx+vw)
	span := min(max(int(math.Round(w)), 0), vx+vw-left)
	total := lipgloss.Width(row)
	left += offset - vx
	rule := strings.Repeat(" ", left) +
		lipgloss.NewStyle().Foreground(style.AccentColor).Render(strings.Repeat("━", span)) +
		strings.Repeat(" ", total-left-span)
	return row + "\n" + rule
}

// restingContentHeights is the height of each sidebar box's list rows at rest:
// the active box takes its share, the others split the rest, and every row is
// used. computeContentHeights is this, mid-animation.
func (m Model) restingContentHeights() []int {
	n := len(m.panels)
	if n == 0 {
		return nil
	}
	sidebarHeight := m.bodyRows()
	borderOverhead := n * 2
	availableRows := sidebarHeight - borderOverhead
	if availableRows < n {
		availableRows = n
	}
	minActive := 4
	minInactive := 2
	needed := minActive + (n-1)*minInactive
	if availableRows < needed {
		heights := make([]int, n)
		for i := range heights {
			if i == int(m.activePanel) {
				heights[i] = max(1, availableRows-(n-1))
			} else {
				heights[i] = 1
			}
		}
		return heights
	}
	activeRows := availableRows * 40 / 100
	if activeRows < minActive {
		activeRows = minActive
	}
	// Its share leaves the other boxes their least.
	activeRows = min(activeRows, availableRows-(n-1)*minInactive)
	remaining := availableRows - activeRows
	inactiveCount := n - 1
	inactiveRows := remaining / max(1, inactiveCount)
	if inactiveRows < minInactive {
		inactiveRows = minInactive
	}
	extra := availableRows - activeRows - inactiveRows*inactiveCount
	heights := make([]int, n)
	for i := range heights {
		if i == int(m.activePanel) {
			heights[i] = activeRows
		} else {
			heights[i] = inactiveRows
		}
		if extra > 0 {
			heights[i]++
			extra--
		}
	}
	return heights
}

func (m Model) renderContent(width, height int) string {
	if m.opCovers() {
		return m.renderOperation(width, height)
	}

	panel := m.panels[m.activePanel]
	// PanelSearch has its own "Searching" path below; skip the generic
	// Updating early-return so that label is reachable (M15 AC-03). A panel read
	// again keeps its rows on screen: its box's label says it is updating.
	if panel.loading && m.activePanel != PanelSearch && !panel.saved() && (!panel.loaded || panel.err != nil) {
		return m.busyText("Updating")
	}
	// A failed load is not an empty list: its error comes before any tab's
	// empty text. A saved panel keeps its rows: its error is on the line above.
	if panel.err != nil && m.activePanel != PanelSearch && !panel.saved() {
		return renderLoadError(panel.err, width)
	}

	switch m.activePanel {
	case PanelFormulae:
		switch m.activeTab {
		case formulaInfoTab:
			f := panel.selectedFormula()
			if f == nil {
				return emptyPanel(width, height)
			}
			return presentation.FormatFormulaInfo(*f, width, m.icons)
		case formulaDepsTab, formulaUsesTab, formulaFilesTab:
			itemName := panel.selectedName()
			if itemName == "" {
				// No item to fetch for: without this explicit state the
				// tab showed a spinner forever because no fetch could be
				// scheduled (r1 finding 28).
				return style.SubtleText.Render("No package selected")
			}
			if f := panel.selectedFormula(); f != nil && m.activeTab == formulaDepsTab {
				return m.formulaDepsView(f, width)
			}
			key := tabKey(m.activePanel, m.activeTab, itemName)
			if content, ok := m.tabContent[key]; ok {
				switch m.activeTab {
				case formulaUsesTab:
					return m.renderUses(content, width)
				case formulaFilesTab:
					return renderFiles(content, width, m.copying)
				}
				return content
			}
			return m.busyText("Loading")
		case formulaCaveatsTab:
			f := panel.selectedFormula()
			if f == nil || f.Caveats == "" {
				return style.SubtleText.Render("No caveats")
			}
			return style.NormalItem.Render(f.Caveats)
		}

	case PanelCasks:
		switch m.activeTab {
		case caskInfoTab:
			c := panel.selectedCask()
			if c == nil {
				return emptyPanel(width, height)
			}
			return presentation.FormatCaskInfo(*c, width, m.icons)
		case caskDepsTab:
			c := panel.selectedCask()
			if c == nil {
				return style.SubtleText.Render(noDependencies)
			}
			view := m.renderDepGroups([]depGroup{
				{heading: "Formulae", names: c.DependsOnFormulae, check: depFormula, tap: c.Tap},
				{heading: "Casks", names: c.DependsOnCasks, check: depCask, tap: c.Tap},
				{heading: "Requirements", names: c.Requirements, check: depNone},
			}, width)
			if view == "" {
				return style.SubtleText.Render(noDependencies)
			}
			return view
		case caskCaveatsTab:
			c := panel.selectedCask()
			if c == nil {
				return style.SubtleText.Render("No cask selected")
			}
			result := style.SubtleText.Render("No caveats") + "\n"
			if c.Caveats != "" {
				result = style.NormalItem.Render(c.Caveats) + "\n"
			}
			if len(c.Artifacts) > 0 {
				result += "\nArtifacts:\n"
				for _, a := range c.Artifacts {
					result += "  " + a + "\n"
				}
			}
			return result
		}

	case PanelStatus:
		switch m.activeTab {
		case statusDashboardTab:
			if !panel.loaded && !panel.saved() {
				return style.SubtleText.Render("Status dashboard not loaded yet — press R to refresh")
			}
			return m.renderDashboard(width, height)
		case statusVulnsTab:
			return m.vulnsTabView(width)
		case statusCleanupTab:
			return m.cleanupTabView(width)
		case statusUnusedTab:
			return m.unusedTabView()
		case statusDoctorTab:
			return m.doctorTabView()
		case statusConfigTab, statusMissingTab:
			// Config/Missing fetch from the loaded dashboard; before the
			// dashboard has loaded there is nothing to fetch, and the old
			// code left a permanent spinner (r1 finding 28).
			itemName := tabItemName(panel)
			if itemName == "" {
				return style.SubtleText.Render("Status dashboard not loaded yet — press R to refresh")
			}
			key := tabKey(m.activePanel, m.activeTab, itemName)
			if content, ok := m.tabContent[key]; ok {
				if m.activeTab == statusConfigTab {
					// The config rows are built uncut (formatConfig), so they
					// are cut to the main width here, with …
					return m.fitLines(content, width)
				}
				return content
			}
			return m.busyText("Loading")
		}

	case PanelTaps:
		if e := panel.selectedTrusted(); e != nil {
			return renderTrustedInfo(panel, *e, width)
		}
		switch m.activeTab {
		case tapInfoTab:
			return renderTapInfo(panel, width)
		case tapTrustTab:
			t := panel.selectedTap()
			if t == nil {
				return style.SubtleText.Render("No tap selected")
			}
			return tapTrustStory(t, !panel.trustUnknown, width)
		case tapFormulaeTab:
			t := panel.selectedTap()
			if t == nil || len(t.FormulaNames) == 0 {
				return style.SubtleText.Render("No formulae in this tap")
			}
			return renderTable(m.pkgColumns(), m.pkgRowsShown(t.FormulaNames, depFormula, "", t.Name), width)
		}

	case PanelServices:
		if m.activeTab == servicesLogsTab {
			return m.renderServiceLogs(width)
		}
		return renderServiceInfo(panel, width, m.icons)

	case PanelOutdated:
		switch m.activeTab {
		case outdatedInfoTab:
			// The outdated panel mixes formulae and casks in one item
			// list; cask rows are indexed past the formulae, so the cask
			// lookup must subtract len(formulae) — indexing selectedCask()
			// with the raw combined index showed the WRONG cask (r1
			// finding 11).
			if f := panel.selectedFormula(); f != nil {
				return m.outdatedFormulaInfo(*f, width)
			}
			if c := panel.selectedOutdatedCask(); c != nil {
				return m.outdatedCaskInfo(*c, width)
			}
			if panel.upToDate() {
				return m.upToDateText()
			}
			return emptyPanel(width, height)
		case outdatedVersionsTab:
			if panel.upToDate() {
				return m.upToDateText()
			}
			return renderOutdatedVersions(panel, m.batch.selected, width)
		}

	case PanelSearch:
		searchBox := style.AccentText.Render("/ ") + m.searchInput.View()
		searchBox = style.NormalItem.Render(searchBox)
		keys := "  / to edit the search"
		if m.searchInput.Focused() {
			keys = "  Enter to search  |  Esc to leave the box"
		}
		help := style.SubtleText.Render(keys)
		top := lipgloss.JoinVertical(lipgloss.Top, searchBox, help, "")

		if len(m.searchResults) == 0 && !m.hasSearchInfo() {
			if !m.panels[PanelSearch].loading {
				return top + "\n" + style.SubtleText.Render("Search for Homebrew packages...")
			}
			return top + "\n" + m.busyText("Searching")
		}
		if m.hasSearchInfo() {
			return top + "\n" + m.renderSearchInfo(width, height-3)
		}
		if m.searchInput.Focused() {
			// Enter searches again while the box has the keys.
			return top
		}
		return top + "\n" + style.SubtleText.Render("Press Enter to see the selected package")
	}

	return emptyPanel(width, height)
}

// renderLoadError is the main pane of a panel whose load failed: the error,
// wrapped to the width, and how to try again.
func renderLoadError(err error, width int) string {
	return style.ErrorText.Width(width).Render(err.Error()) + "\n" + style.SubtleText.Render("Press R to try again")
}

// outdatedFormulaInfo is the Info tab of an outdated formula. Its row from brew
// outdated holds only the name, the versions and pinned, so the package comes
// from the Formulae list of this session when that list has it; otherwise only the row's
// fields show.
func (m Model) outdatedFormulaInfo(row brew.Formula, width int) string {
	for _, f := range m.liveFormulae() {
		if f.Ref() == row.Ref() {
			f.Version, f.NewVersion, f.Outdated, f.Pinned = row.Version, row.NewVersion, row.Outdated, row.Pinned
			return presentation.FormatFormulaInfo(f, width, m.icons)
		}
	}
	return presentation.FormatOutdatedInfo(row.Name, row.Version, row.NewVersion, row.Pinned, width, m.icons)
}

// outdatedCaskInfo is outdatedFormulaInfo for an outdated cask. brew outdated names
// a cask by its token alone, so it is matched by that; a token is installed once.
func (m Model) outdatedCaskInfo(row brew.Cask, width int) string {
	for _, c := range m.liveCasks() {
		if c.Name == row.Name {
			c.Version, c.NewVersion, c.Outdated, c.Pinned = row.Version, row.NewVersion, row.Outdated, row.Pinned
			return presentation.FormatCaskInfo(c, width, m.icons)
		}
	}
	return presentation.FormatOutdatedInfo(row.Name, row.Version, row.NewVersion, row.Pinned, width, m.icons)
}

// hasSearchInfo is whether the search pane has an info result to show: the
// parsed info, or the error that replaced it.
func (m Model) hasSearchInfo() bool {
	return m.searchInfo != nil || m.searchInfoErr != nil
}

func (m Model) renderSearchInfo(width, height int) string {
	if m.searchInfoErr != nil {
		return style.ErrorBadge.Render(m.searchInfoErr.Error())
	}
	info := m.searchInfo

	ver := info.Version
	if info.Bottled {
		ver += " (bottled)"
	}
	status, role := searchStatus(info, m.icons)
	result := presentation.Detail([]presentation.Field{
		{Label: "Name", Value: info.Name},
		{Label: "Version", Value: ver},
		{Label: "Type", Value: info.Type},
		{Label: "Status", Value: status, Role: role},
		{Label: "License", Value: info.License},
		{Label: "Homepage", Value: info.Homepage, Role: style.InfoColor},
		{Label: "Description", Value: info.Description, Prose: true},
	}, width)

	if view := m.renderDepGroups(info.Groups, width); view != "" {
		result += "\n\n" + style.AccentText.Render("Dependencies:") + "\n" + view
	}
	if info.Caveats != "" {
		result += "\n\n" + presentation.Detail([]presentation.Field{
			{Label: "Caveats", Value: info.Caveats, Prose: true},
		}, width)
	}
	return result
}

// searchStatus is the Status row of a search result: installed with its
// install path, or not installed.
func searchStatus(info *pkgInfo, icons style.Icons) (string, color.Color) {
	if !info.Installed {
		return "not installed", style.MutedColor
	}
	status := "installed"
	if info.InstallPath != "" {
		status += " (" + info.InstallPath + ")"
	}
	return presentation.WithIcon(icons.Installed, status), style.SuccessColor
}
