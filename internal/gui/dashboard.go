package gui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/presentation"
	"lazybrew/internal/gui/style"
	"lazybrew/internal/gui/textutil"
)

// dashboardCardWidth is the narrowest a card is when two share a row: the main
// area must be at least twice this wide for two columns; narrower, the cards stack.
const dashboardCardWidth = 36

// minCardH is the least height of a card in the grid: its border top and bottom
// and three body rows.
const minCardH = 5

// stackedListRows is how many rows a list card shows when the cards stack; a
// longer list ends in its "… N more" row.
const stackedListRows = 5

// dashboardCopyWidth is the widest a copy of the dashboard is drawn.
const dashboardCopyWidth = 100

// renderDashboard draws the Status dashboard in width cells by height rows. Until
// its read lands, a dashboard with saved parts shows their counts under a line
// that says so; the line takes one of the rows.
func (m Model) renderDashboard(width, height int) string {
	if p := m.panels[PanelStatus]; p.saved() {
		// A copy says how old the counts are, also while they are being read.
		line := cutLines(m.savedLine(p.asOf, m.updating(p) && !m.copying, p.err), width)
		return line + "\n" + m.cardsModel().dashboardCards(width, max(0, height-1))
	}
	return m.dashboardCards(width, height)
}

// cardsModel is the model the cards are drawn from: a copy whose status is the
// saved counts when the Status panel shows saved ones.
func (m Model) cardsModel() Model {
	if m.panels[PanelStatus].saved() {
		m.status = m.dashboardStatus()
	}
	return m
}

// dashCard is one card of the Status dashboard. draw gives its right-hand label
// and its body, laid out in inner cells. target is what a click on the card opens,
// except on a list row or a line of the body that has its own.
type dashCard struct {
	title  string
	draw   func(inner int) (borderLabel, cardBody)
	target dashTarget
}

// cardBody is what a card holds: head, the lines that are always shown whole, then
// a list of n rows, which may be cut. A row is laid out only when it is shown.
// headTargets and rowTarget say what a click on a line opens (lineTarget). extra is
// how many head lines do not count against a stacked card's row limit.
type cardBody struct {
	head        []string
	headTargets []dashTarget
	extra       int
	n           int
	row         func(i int) string
	rowTarget   func(i int) dashTarget
}

// textBody is a body with no list: the lines of text.
func textBody(text string) cardBody {
	return cardBody{head: strings.Split(text, "\n")}
}

// want is how many rows the whole body takes.
func (b cardBody) want() int {
	return len(b.head) + b.n
}

// least is the fewest rows the body can be cut to: its head, and one row for its
// list.
func (b cardBody) least() int {
	return len(b.head) + min(b.n, 1)
}

// shown is how many list rows the body draws in rows rows: all of them, or one
// fewer than fit when some do not, the last row being "… N more". 0 is no limit.
func (b cardBody) shown(rows int) int {
	if room := max(1, rows-len(b.head)); rows > 0 && b.n > room {
		return room - 1
	}
	return b.n
}

// lineTarget is what a click on line k of the body opens, the body drawn in rows
// rows: a head line's target, a shown list row's, else def (the card's own).
func (b cardBody) lineTarget(k, rows int, def dashTarget) dashTarget {
	if k < len(b.head) {
		if k < len(b.headTargets) {
			return b.headTargets[k]
		}
		return def
	}
	if i := k - len(b.head); i < b.shown(rows) && b.rowTarget != nil {
		return b.rowTarget(i)
	}
	return def
}

// text draws the body in at most rows rows, never fewer than least; 0 is no limit.
// When some of the list does not fit, the last row says how many are left. Each
// line starts one blank cell in.
func (b cardBody) text(rows int) string {
	shown := b.shown(rows)
	lines := slices.Clone(b.head)
	for i := 0; i < shown; i++ {
		lines = append(lines, b.row(i))
	}
	if left := b.n - shown; left > 0 {
		lines = append(lines, style.SubtleText.Render(fmt.Sprintf("… %d more", left)))
	}
	return " " + strings.ReplaceAll(strings.Join(lines, "\n"), "\n", "\n ")
}

// body is the card's label and body for a box w cells wide: one blank cell is left
// inside each border.
func (c dashCard) body(w int) (borderLabel, cardBody) {
	return c.draw(max(0, w-4))
}

// dashCards are the cards in the order they stack: Homebrew, Health, Packages,
// Outdated, Services, Taps. The grid pairs them (gridCards).
func (m Model) dashCards() []dashCard {
	return []dashCard{
		{"Homebrew", m.homebrewCard, statusTarget(statusConfigTab)},
		{"Health", m.healthCard, statusTarget(statusDoctorTab)},
		{"Packages", m.packagesCard, panelTarget(PanelFormulae)},
		{"Outdated", m.outdatedCard, panelTarget(PanelOutdated)},
		{"Services", m.servicesCard, panelTarget(PanelServices)},
		{"Taps", m.tapsCard, panelTarget(PanelTaps)},
	}
}

// placedCard is a card and the box it is drawn in, in dashboard cells: x and y
// count from the dashboard's top left. rows is the limit given to cardBody.text.
type placedCard struct {
	card       dashCard
	x, y, w, h int
	rows       int
}

// placeCards is where each card is drawn, in the layout dashboardCards chooses. A
// copy is one column, 100 cells wide at most, its lists whole. Otherwise two
// columns when the width allows them (placeGrid), else one column of cards as tall
// as their bodies, with lists cut to stackedListRows.
func (m Model) placeCards(width, height int) []placedCard {
	if m.copying {
		return placeStacked(m.dashCards(), min(width, dashboardCopyWidth), 0)
	}
	if width < 2*dashboardCardWidth {
		return placeStacked(m.dashCards(), width, stackedListRows)
	}
	return m.placeGrid(width, height)
}

// dashboardCards draws the six cards in width cells by height rows, where placeCards
// puts them.
func (m Model) dashboardCards(width, height int) string {
	return drawCards(m.placeCards(width, height))
}

// placeStacked places the cards one under another, each width cells wide and as
// tall as its body, with at most rows body rows (0 is no limit).
func placeStacked(cards []dashCard, width, rows int) []placedCard {
	placed := make([]placedCard, 0, len(cards))
	y := 0
	for _, c := range cards {
		_, body := c.body(width)
		limit := rows
		if limit > 0 {
			limit += body.extra
		}
		h := lipgloss.Height(body.text(limit)) + 2
		placed = append(placed, placedCard{card: c, y: y, w: width, h: h, rows: limit})
		y += h
	}
	return placed
}

// placeGrid places the cards in two columns, width cells wide and height rows
// tall. The first row is as tall as its taller body; the other two share the rest
// (splitRows). Each row's two cards are the same height.
func (m Model) placeGrid(width, height int) []placedCard {
	left := width / 2
	cards := m.dashCards()
	pairs := [3][2]dashCard{{cards[0], cards[2]}, {cards[1], cards[3]}, {cards[4], cards[5]}}
	// want and least are the outer height of each row: its whole bodies, and what
	// they can be cut to.
	var want, least [3]int
	for i, pair := range pairs {
		_, l := pair[0].body(left)
		_, r := pair[1].body(width - left)
		want[i] = max(l.want(), r.want()) + 2
		least[i] = max(l.least()+2, r.least()+2, minCardH)
	}
	second, third := splitRows(height-want[0], want[1], want[2], least[1], least[2])

	placed := make([]placedCard, 0, 6)
	y := 0
	for i, h := range [3]int{want[0], second, third} {
		placed = append(placed,
			placedCard{card: pairs[i][0], y: y, w: left, h: h, rows: h - 2},
			placedCard{card: pairs[i][1], x: left, y: y, w: width - left, h: h, rows: h - 2})
		y += h
	}
	return placed
}

// drawCards draws placed cards: those that share a y are one row, side by side, and
// the rows go one under another.
func drawCards(placed []placedCard) string {
	var rows []string
	var row []string
	for i, pc := range placed {
		row = append(row, pc.draw())
		if i+1 == len(placed) || placed[i+1].y != pc.y {
			if len(row) == 1 {
				rows = append(rows, row[0])
			} else {
				rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, row...))
			}
			row = nil
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}

// draw is the card's box: its title and label, and its body cut to the rows.
func (pc placedCard) draw() string {
	label, body := pc.card.body(pc.w)
	return panel(titled(pc.card.title), label, body.text(pc.rows), pc.w, pc.h, false)
}

// target is what a click at column x, row y of the dashboard opens, for a card
// that covers the cell. The border, the blank rows and "… N more" open the card's
// own target; a list row, or a body line with a target, opens its own.
func (pc placedCard) target(x, y int) dashTarget {
	_, body := pc.card.body(pc.w)
	k := y - pc.y - 1 // the top border is row 0
	if x <= pc.x || x >= pc.x+pc.w-1 || k < 0 || k >= pc.h-2 {
		return pc.card.target
	}
	return body.lineTarget(k, pc.rows, pc.card.target)
}

// cardBox draws card c as a w by h box, its list cut to the rows inside.
func cardBox(c dashCard, w, h int) string {
	return placedCard{card: c, w: w, h: h, rows: h - 2}.draw()
}

// splitRows shares total rows between two stacked cards that want a and b. Each
// gets what it wants when both fit, and half of what is left over; else the one
// that wants less than half keeps it and the other takes the rest. Neither is
// under its least: on a short screen the pane scrolls.
func splitRows(total, a, b, leastA, leastB int) (int, int) {
	a, b = max(a, leastA), max(b, leastB)
	total = max(total, leastA+leastB)
	half := total / 2
	switch {
	case a+b <= total:
		a += (total - a - b) / 2
	case a <= half:
	case b <= total-half:
		a = total - b
	default:
		a = half
	}
	a = min(max(a, leastA), total-leastB)
	return a, total - a
}

// homebrewCard is the Homebrew card: the version and the prefix.
func (m Model) homebrewCard(inner int) (borderLabel, cardBody) {
	s := m.status
	// While the saved counts show, what is not saved is still being read.
	missing := "unknown"
	if m.panels[PanelStatus].saved() {
		missing = "…"
	}
	return borderLabel{}, textBody(presentation.Detail([]presentation.Field{
		{Label: "Version", Value: valueOr(s.Version, missing)},
		{Label: "Prefix", Value: valueOr(s.Prefix, missing)},
	}, inner))
}

// healthCard is the Health card: its label counts the last doctor run's warnings.
// Its body lists them, one row each, when that run is the one the counts came from;
// else it is the status line (healthBody). Problems come first, then the lines of the
// checks that have run (healthChecks), then the list.
func (m Model) healthCard(inner int) (borderLabel, cardBody) {
	s := m.status
	var label borderLabel
	if s.Doctor.Known && s.Doctor.N > 0 {
		label = borderLabel{full: style.WarningText.Render(fmt.Sprintf("%d %s", s.Doctor.N, plural(s.Doctor.N, "warning", "warnings"))), count: true}
	}
	checks, checkTargets := m.healthChecks(inner)
	run := m.doctorLast
	if m.doctorPending || run == nil || run.err != nil || !s.Doctor.Known || s.Doctor.N == 0 || len(run.warnings) != s.Doctor.N {
		head, targets := withChecks(strings.Split(m.healthBody(inner), "\n"), checks, checkTargets)
		return label, cardBody{head: head, headTargets: targets}
	}
	var problems []string
	for _, p := range s.Problems {
		problems = append(problems, warningLines(p, inner)...)
	}
	head, targets := withChecks(problems, checks, checkTargets)
	return label, cardBody{head: head, headTargets: targets, extra: len(checks), n: len(run.warnings), row: func(i int) string {
		title := presentation.WithIcon(m.icons.Warn, run.warnings[i].Title)
		if m.copying {
			return strings.Join(warningLines(title, inner), "\n")
		}
		return style.WarningText.Render(textutil.Clip(title, inner))
	}}
}

// withChecks adds the check lines after the base lines of the card's head. The base
// lines keep the card's own target, which is Doctor; each check line opens its tab.
// With no check lines the head is base, and no targets are set.
func withChecks(base, checks []string, checkTargets []dashTarget) ([]string, []dashTarget) {
	if len(checks) == 0 {
		return base, nil
	}
	head := append(slices.Clone(base), checks...)
	targets := make([]dashTarget, 0, len(head))
	for range base {
		targets = append(targets, statusTarget(statusDoctorTab))
	}
	return head, append(targets, checkTargets...)
}

// healthCheck is one line of the Health card for a check that has run: its field and
// the tab a click on the line opens.
type healthCheck struct {
	field presentation.Field
	tab   dashTarget
}

// healthChecks are the Health card's lines for the other checks with a result this
// session, in the order Missing, Vulns, Cleanup, Unused, each with its target. A
// check with no result has no line. Nothing here starts a read.
func (m Model) healthChecks(inner int) ([]string, []dashTarget) {
	var checks []healthCheck
	if f, ok := m.missingCheck(); ok {
		checks = append(checks, healthCheck{f, statusTarget(statusMissingTab)})
	}
	if f, ok := m.vulnsCheck(); ok {
		checks = append(checks, healthCheck{f, statusTarget(statusVulnsTab)})
	}
	if f, ok := m.cleanupCheck(); ok {
		checks = append(checks, healthCheck{f, statusTarget(statusCleanupTab)})
	}
	if f, ok := m.unusedCheck(); ok {
		checks = append(checks, healthCheck{f, statusTarget(statusUnusedTab)})
	}
	if len(checks) == 0 {
		return nil, nil
	}
	fields := make([]presentation.Field, len(checks))
	for i, c := range checks {
		fields[i] = c.field
	}
	var lines []string
	var targets []dashTarget
	k := -1
	for _, line := range strings.Split(presentation.Detail(fields, inner), "\n") {
		// A field's first row starts with its label; a wrapped value's rows start blank
		// and belong to the field above.
		if !strings.HasPrefix(ansi.Strip(line), " ") {
			k++
		}
		lines = append(lines, line)
		targets = append(targets, checks[k].tab)
	}
	return lines, targets
}

// checkField is a Health check's line: its label, and its value in role, with icon
// before it when icon is not "". A value that does not fit wraps.
func checkField(label, icon, value string, role color.Color) presentation.Field {
	return presentation.Field{Label: label, Value: presentation.WithIcon(icon, value), Role: role, Prose: true}
}

// missingCheck is the Missing line: how many formulae have something missing, or
// that the read failed. It has no line while the Missing tab has no content, so a
// refresh that clears the tab hides it.
func (m Model) missingCheck() (presentation.Field, bool) {
	if _, ok := m.tabContent[tabKey(PanelStatus, statusMissingTab, statusItemName)]; !ok {
		return presentation.Field{}, false
	}
	n := m.missing.count
	switch {
	case m.missing.failed:
		return checkField("Missing", m.icons.Warn, "check failed", style.WarningColor), true
	case n == 0:
		return checkField("Missing", m.icons.OK, "none", style.SuccessColor), true
	}
	return checkField("Missing", "", fmt.Sprintf("%d %s", n, plural(n, "formula", "formulae")), style.WarningColor), true
}

// vulnsCheck is the Vulns line: the check's state, and what the last finished scan
// found. A scan that predates the last package change says so.
func (m Model) vulnsCheck() (presentation.Field, bool) {
	switch m.vulns.status {
	case vulnsRunning:
		return checkField("Vulns", "", "checking", style.SubtleColor), true
	case vulnsFailed:
		return checkField("Vulns", m.icons.Warn, "check failed", style.WarningColor), true
	case vulnsDone:
	default:
		return presentation.Field{}, false
	}
	r := m.vulns.report
	var f presentation.Field
	affected := affectedPackages(r.Findings)
	switch {
	case !r.Parsed:
		f = checkField("Vulns", "", "see the Vulns tab", style.SubtleColor)
	case len(affected) > 0:
		worst := 0
		for _, a := range affected {
			worst = max(worst, worstRank(a))
		}
		n := len(affected)
		value := fmt.Sprintf("%d %s", n, plural(n, "package", "packages"))
		if worst >= brew.SeverityRank("HIGH") {
			f = checkField("Vulns", m.icons.Error, value, style.ErrorColor)
		} else {
			f = checkField("Vulns", m.icons.Warn, value, style.WarningColor)
		}
	case vulnsIncomplete(r):
		f = checkField("Vulns", m.icons.Warn, "none found, scan incomplete", style.WarningColor)
	case m.vulns.stale:
		// An all-clear from before the last change is not one.
		f = checkField("Vulns", m.icons.Warn, "none found", style.WarningColor)
	default:
		f = checkField("Vulns", m.icons.OK, "none found", style.SuccessColor)
	}
	if m.vulns.stale {
		f.Value += ", outdated scan"
	}
	return f, true
}

// cleanupCheck is the Cleanup line: what brew cleanup would free, from its dry run.
func (m Model) cleanupCheck() (presentation.Field, bool) {
	p := m.previews
	switch {
	case p.cleanupErr != nil:
		return checkField("Cleanup", m.icons.Warn, "check failed", style.WarningColor), true
	case p.cleanup == nil:
		return presentation.Field{}, false
	case len(p.cleanup.Items) > 0:
		value := p.cleanup.Total + " to free"
		if p.cleanup.Total == "" {
			n := len(p.cleanup.Items)
			value = fmt.Sprintf("%d %s", n, plural(n, "item", "items"))
		}
		return checkField("Cleanup", "", value, style.WarningColor), true
	case len(p.cleanup.Raw) > 0:
		return checkField("Cleanup", "", "see the Cleanup tab", style.SubtleColor), true
	case len(p.cleanup.Unused) > 0:
		// brew cleanup runs autoremove too.
		n := len(p.cleanup.Unused)
		return checkField("Cleanup", "", fmt.Sprintf("%d unused %s", n, plural(n, "formula", "formulae")), style.WarningColor), true
	}
	return checkField("Cleanup", m.icons.OK, "nothing to clean", style.SuccessColor), true
}

// unusedCheck is the Unused line: how many formulae autoremove would uninstall.
func (m Model) unusedCheck() (presentation.Field, bool) {
	p := m.previews
	switch {
	case p.unusedErr != nil:
		return checkField("Unused", m.icons.Warn, "check failed", style.WarningColor), true
	case p.unused == nil:
		return presentation.Field{}, false
	case len(p.unused.Formulae) > 0:
		n := len(p.unused.Formulae)
		return checkField("Unused", "", fmt.Sprintf("%d %s", n, plural(n, "formula", "formulae")), style.WarningColor), true
	case len(p.unused.Raw) > 0:
		return checkField("Unused", "", "see the Unused tab", style.SubtleColor), true
	}
	return checkField("Unused", m.icons.OK, "none", style.SuccessColor), true
}

// packagesCard is the Packages card.
func (m Model) packagesCard(inner int) (borderLabel, cardBody) {
	body := textBody(m.packagesBody(inner))
	body.headTargets = packagesTargets(body.head)
	return borderLabel{}, body
}

// outdatedCard is the Outdated list: every outdated formula, then every cask.
func (m Model) outdatedCard(inner int) (borderLabel, cardBody) {
	p := m.panels[PanelOutdated].fullView()
	return m.listLabel(p), m.listBody(p, allIndices(len(p.formulae)+len(p.casks)), inner)
}

// servicesCard is the Services list: failed first, then running, then the rest.
// Its label counts the running services once they are read.
func (m Model) servicesCard(inner int) (borderLabel, cardBody) {
	p := m.panels[PanelServices].fullView()
	label := m.sidebarLabel(p)
	if p.live() && p.err == nil && !m.updating(p) && len(p.services) > 0 {
		running := 0
		for _, svc := range p.services {
			if svc.Status == brew.ServiceStarted {
				running++
			}
		}
		label = borderLabel{
			full:  style.SubtleText.Render(fmt.Sprintf("%d of %d running", running, len(p.services))),
			short: style.SubtleText.Render(fmt.Sprint(len(p.services))),
		}
	}
	return label, m.listBody(p, serviceOrder(p.services), inner)
}

// tapsCard is the Taps list: the taps only, not the trusted items under them.
func (m Model) tapsCard(inner int) (borderLabel, cardBody) {
	p := m.panels[PanelTaps].fullView()
	var order []int
	for i, r := range p.tapRows {
		if r.tap >= 0 {
			order = append(order, i)
		}
	}
	return m.listLabel(p), m.listBody(p, order, inner)
}

// listLabel is a list card's label: its panel's sidebar label, which says when the
// rows are old or being read. A copy says how old saved rows are in both cases.
func (m Model) listLabel(p *panelData) borderLabel {
	if m.copying && p.saved() {
		return savedLabel(p)
	}
	return m.sidebarLabel(p)
}

// listBody is the list of panel p: the rows at order, one line each, never wrapped.
// With no rows it says why (emptyList).
func (m Model) listBody(p *panelData, order []int, inner int) cardBody {
	if len(order) == 0 {
		return textBody(m.emptyList(p, inner))
	}
	return cardBody{
		n:         len(order),
		row:       func(i int) string { return m.listRow(p, order[i], inner) },
		rowTarget: func(i int) dashTarget { return dashTarget{panel: p.id, row: order[i]} },
	}
}

// listRow is row idx of panel p's list as the card draws it: its typed row, laid
// out at w cells with no marker and no highlight.
func (m Model) listRow(p *panelData, idx, w int) string {
	cells, ok := p.typedRow(idx, m.icons)
	if !ok {
		cells = sidebarCells{name: p.items[idx]}
	}
	return layoutSidebarRow(cells, sidebarRowRoles{nameRole: style.NormalItem}, w, false)
}

// emptyList is the body of a list card with no rows. In order: the panel's read
// failed, the panel landed and is empty, its read is on its way (nothing, the label
// says so), else what the status counts say.
func (m Model) emptyList(p *panelData, inner int) string {
	s := m.status
	switch {
	case p.err != nil:
		first, _, _ := strings.Cut(p.err.Error(), "\n")
		return strings.Join(append(warningLines(first, inner), style.SubtleText.Render("Press R to retry")), "\n")
	case p.live():
		switch p.id {
		case PanelOutdated:
			return m.upToDateText()
		case PanelServices:
			return style.SubtleText.Render("No services")
		case PanelTaps:
			return style.SubtleText.Render("No taps")
		}
	case m.copying && p.saved():
		// The label of a copy is the age, not "Updating": say what the saved list held.
		if p.id == PanelTaps {
			return style.SubtleText.Render("No taps")
		}
		return style.SubtleText.Render("Nothing outdated")
	case m.updating(p):
		return ""
	}
	switch p.id {
	case PanelServices:
		return m.servicesBody(inner)
	case PanelTaps:
		return tapsBody(s, inner)
	}
	return presentation.Detail([]presentation.Field{outdatedField(s.Outdated, m.outdatedPending())}, inner)
}

// serviceOrder is the order of the Services list: failed services first, then
// running ones, then the rest, each group in the panel's order. It returns indices,
// so the panel's own slice keeps its order.
func serviceOrder(services []brew.Service) []int {
	rank := func(s brew.Service) int {
		switch s.Status {
		case brew.ServiceError:
			return 0
		case brew.ServiceStarted:
			return 1
		}
		return 2
	}
	order := make([]int, 0, len(services))
	for r := 0; r < 3; r++ {
		for i, s := range services {
			if rank(s) == r {
				order = append(order, i)
			}
		}
	}
	return order
}

// allIndices is 0 to n-1.
func allIndices(n int) []int {
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	return idx
}

// packagesBody is the Packages card: the installed counts, and the outdated
// count with its gauge once that count is known.
func (m Model) packagesBody(inner int) string {
	s := m.status
	body := presentation.Detail([]presentation.Field{
		countField("Formulae", s.Formulae, "installed"),
		countField("Casks", s.Casks, "installed"),
		outdatedField(s.Outdated, m.outdatedPending()),
	}, inner)
	if !s.Outdated.Known {
		return body
	}
	installed := 0
	if s.Formulae.Known && s.Casks.Known {
		installed = s.Formulae.N + s.Casks.N
	}
	return body + "\n" + outdatedGauge(s.Outdated.N, installed, inner)
}

// tapsBody is the Taps card: the total, and how many are official and not.
func tapsBody(s statusSummary, inner int) string {
	if !s.Taps.Known {
		return presentation.Detail([]presentation.Field{countField("Taps", s.Taps, "")}, inner)
	}
	return presentation.Detail([]presentation.Field{
		{Label: "Total", Value: fmt.Sprint(s.Taps.N)},
		{Label: "Official", Value: fmt.Sprint(s.OfficialTaps)},
		{Label: "Third-party", Value: fmt.Sprint(s.Taps.N - s.OfficialTaps)},
	}, inner)
}

// servicesBody is the Services card's counts: the running services, the failed
// ones when there are any, and the rest as not running, each with its icon.
func (m Model) servicesBody(inner int) string {
	s := m.status
	if !s.Services.Known {
		// Services are not saved: while the dashboard shows saved counts, the
		// Services count is pending, not unknown.
		if m.panels[PanelStatus].saved() {
			return presentation.Detail([]presentation.Field{{Label: "Services", Value: "…", Role: style.SubtleColor}}, inner)
		}
		return presentation.Detail([]presentation.Field{countField("Services", s.Services, "")}, inner)
	}
	fields := []presentation.Field{
		{Label: "Running", Value: presentation.WithIcon(m.icons.Running, fmt.Sprint(s.ServicesStarted)), Role: style.SuccessColor},
	}
	if s.ServicesError > 0 {
		fields = append(fields, presentation.Field{Label: "Error", Value: presentation.WithIcon(m.icons.Error, fmt.Sprint(s.ServicesError)), Role: style.ErrorColor})
	}
	notRunning := s.Services.N - s.ServicesStarted - s.ServicesError
	fields = append(fields, presentation.Field{Label: "Not running", Value: presentation.WithIcon(m.icons.Stopped, fmt.Sprint(notRunning)), Role: style.MutedColor})
	return presentation.Detail(fields, inner)
}

// healthBody is the Health card's status line: a pending line while the doctor
// read is out, the doctor summary when a run has answered, the reason when its run
// failed, the prompt to run it when none has, and the sources that failed. A line
// the card is too narrow for wraps, so a timeout or a failure is read whole.
func (m Model) healthBody(inner int) string {
	s := m.status
	var rows []string
	switch {
	case m.doctorPending:
		rows = append(rows, m.busyText("Running doctor"))
	case s.DoctorErr != "":
		rows = append(rows, warningLines(presentation.WithIcon(m.icons.Warn, "doctor unavailable: "+s.DoctorErr), inner)...)
	case !s.Doctor.Known:
		rows = append(rows, style.SubtleText.Render("press d to run doctor"))
	case s.Doctor.N == 0:
		rows = append(rows, style.SuccessText.
			Render(presentation.WithIcon(m.icons.OK, "ready to brew")))
	default:
		rows = append(rows, style.WarningText.
			Render(presentation.WithIcon(m.icons.Warn, fmt.Sprintf("%d %s", s.Doctor.N, plural(s.Doctor.N, "warning", "warnings")))))
	}
	for _, p := range s.Problems {
		rows = append(rows, warningLines(p, inner)...)
	}
	return strings.Join(rows, "\n")
}

// warningLines is text in the Warning role, wrapped to inner cells and one row per
// wrapped line.
func warningLines(text string, inner int) []string {
	warning := style.WarningText
	var out []string
	for _, line := range strings.Split(ansi.Wrap(text, inner, ""), "\n") {
		out = append(out, warning.Render(line))
	}
	return out
}

// countField is a count row: the number and its noun, or not loaded.
func countField(label string, c knownCount, noun string) presentation.Field {
	if !c.Known {
		return presentation.Field{Label: label, Value: "not loaded", Role: style.SubtleColor}
	}
	if noun == "" {
		return presentation.Field{Label: label, Value: fmt.Sprint(c.N)}
	}
	return presentation.Field{Label: label, Value: fmt.Sprintf("%d %s", c.N, noun)}
}

// outdatedPending reports whether the Outdated count is on its way: the preload
// has that read queued or in flight. Without the preload, or once its read has
// failed, the count is not loaded and R is how to load it.
func (m Model) outdatedPending() bool {
	p := m.panels[PanelOutdated]
	return m.cfg.GUI.Preload && !p.loaded && p.err == nil
}

// outdatedField is the Outdated row. Unknown is said so, never shown as 0: as
// loading while its preload read is on its way, else as not loaded.
func outdatedField(c knownCount, pending bool) presentation.Field {
	switch {
	case !c.Known && pending:
		return presentation.Field{Label: "Outdated", Value: "loading…", Role: style.SubtleColor}
	case !c.Known:
		return presentation.Field{Label: "Outdated", Value: "not loaded — press R", Role: style.SubtleColor}
	case c.N > 0:
		return presentation.Field{Label: "Outdated", Value: fmt.Sprintf("%d %s", c.N, plural(c.N, "package", "packages")), Role: style.WarningColor}
	default:
		return presentation.Field{Label: "Outdated", Value: "0 packages", Role: style.SuccessColor}
	}
}

// outdatedGauge is the bar under Outdated: the current share of the installed
// packages as a solid run, then a dashed tail for the outdated ones. With
// nothing outdated it is all solid, in the Success role; otherwise the solid
// run is in the Warning role.
func outdatedGauge(outdated, installed, width int) string {
	if outdated == 0 {
		return style.SuccessText.Render(strings.Repeat("━", width))
	}
	current := 0
	if installed > 0 {
		current = min(width, max(0, width*(installed-outdated)/installed))
	}
	solid := style.WarningText.Render(strings.Repeat("━", current))
	dashed := style.MutedText.Render(strings.Repeat("╌", width-current))
	return solid + dashed
}

// valueOr is s, or the fallback when s is empty.
func valueOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// missingRead is the Missing read as the Health card counts it: how many formulae
// have something missing, or that the read failed.
type missingRead struct {
	count  int
	failed bool
}

// missingFormulae is how many formulae the Missing read names: each counts once,
// however many dependencies it lacks.
func missingFormulae(deps []brew.MissingDep) int {
	seen := make(map[string]bool, len(deps))
	for _, d := range deps {
		seen[d.Formula] = true
	}
	return len(seen)
}

// missingView is the Missing tab: one warning row per formula with a missing
// dependency, or the satisfied line when brew reports none.
func missingView(deps []brew.MissingDep, icons style.Icons) string {
	if len(deps) == 0 {
		return style.SuccessText.
			Render(presentation.WithIcon(icons.OK, "All dependencies satisfied"))
	}
	rows := make([]string, 0, len(deps))
	for _, d := range deps {
		rows = append(rows, style.WarningText.
			Render(presentation.WithIcon(icons.Warn, d.Formula+": missing "+d.Missing)))
	}
	return strings.Join(rows, "\n")
}

// doctorRun is a brew doctor run that answered: its warnings, or the error it
// failed with.
type doctorRun struct {
	warnings []brew.DoctorWarning
	err      error
}

// doctorTabView is the Doctor tab. It draws the last run that answered: the
// spinner while the first run is out, the reason when the last run failed, else
// its warnings. The Health card reads the same run (landDoctor). While a newer
// run is out the last one stays, under a line that says so.
func (m Model) doctorTabView() string {
	if m.doctorLast != nil && m.doctorPending {
		m.doctorPending = false
		return m.busyText("Running doctor again") + "\n\n" + m.doctorTabView()
	}
	switch {
	case m.doctorLast == nil && m.doctorPending:
		return m.busyText("Loading")
	case m.doctorLast == nil:
		return style.SubtleText.Render("press d to run doctor")
	case m.doctorLast.err != nil:
		return style.WarningText.Render(presentation.WithIcon(m.icons.Warn, "doctor unavailable: "+m.doctorLast.err.Error()))
	}
	return doctorView(m.doctorLast.warnings, m.icons)
}

// doctorView is the Doctor tab: each warning as its own block, a heading line
// with the warning icon and the details in Text, blocks separated by a blank
// line. A clean run reads as ready to brew.
func doctorView(warnings []brew.DoctorWarning, icons style.Icons) string {
	if len(warnings) == 0 {
		return style.SuccessText.
			Render(presentation.WithIcon(icons.OK, "Your system is ready to brew."))
	}
	blocks := make([]string, 0, len(warnings))
	for _, w := range warnings {
		heading := style.WarningText.Render(presentation.WithIcon(icons.Warn, w.Title))
		blocks = append(blocks, heading+"\n"+style.NormalItem.Render(strings.TrimRight(w.Details, "\n")))
	}
	return strings.Join(blocks, "\n\n")
}
