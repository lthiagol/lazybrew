package gui

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/gui/anim"
	"lazybrew/internal/gui/presentation"
	"lazybrew/internal/gui/style"
)

// operationTailLines is how many output lines a step shows under its title.
const operationTailLines = 2

// operationMaxLines is how many output lines an Operation keeps. The step state
// is updated as each line arrives, so the lines dropped past it change nothing
// the view shows.
const operationMaxLines = 5000

// operationBarWidth is the widest the batch progress bar draws.
const operationBarWidth = 40

// operationCloseHint ends the status row of a finished operation: Esc closes it.
const operationCloseHint = " · Esc to close"

// operationRetryKeys says how a retry in the terminal is run and closed: Enter
// runs it, Esc closes it. It ends the status row of a failed operation that the
// row holds it, and is the line under the row when it does not.
const operationRetryKeys = "Enter  run in this terminal · Esc  close"

// operationRetryHint is operationRetryKeys after the status row's text.
const operationRetryHint = " · " + operationRetryKeys

// operationRetryFailure is the failed row's text for a refusal the retry runs.
const operationRetryFailure = "Failed: needs sudo"

// operationCopyHint ends the status row of an open overlay: y copies it.
const operationCopyHint = " · y copy"

// operationAutoClose is how long a successful operation stays on screen before
// it closes itself. The toast has already said it finished. Tests shorten it.
var operationAutoClose = 2 * time.Second

// autoCloseCmd starts the timer that closes a successful operation. A batch
// with tasks still queued or running gets none: the last task's success starts
// the timer.
func (m Model) autoCloseCmd() tea.Cmd {
	if m.opState == nil || m.opState.Status != opSuccess || m.batchCount > 0 {
		return nil
	}
	op := m.opState
	return tea.Tick(operationAutoClose, func(time.Time) tea.Msg {
		return opAutoCloseMsg{op: op}
	})
}

// opStep is one `==> ` step of a brew run and the output lines after it.
type opStep struct {
	title  string
	output []string
}

// addStepLine adds one line of brew's output to the steps. A step keeps only
// its last operationTailLines lines of output: the ones its row shows.
func addStepLine(steps []opStep, line string) []opStep {
	if rest, ok := strings.CutPrefix(line, "==> "); ok {
		return append(steps, opStep{title: strings.TrimSpace(rest)})
	}
	if len(steps) == 0 || strings.TrimSpace(line) == "" {
		return steps
	}
	last := &steps[len(steps)-1]
	last.output = append(last.output, line)
	if len(last.output) > operationTailLines {
		last.output = last.output[1:]
	}
	return steps
}

// formatElapsed reads a duration as the Operation view shows it: 12s, 1m04s.
func formatElapsed(d time.Duration) string {
	secs := int(max(0, d).Truncate(time.Second) / time.Second)
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	return fmt.Sprintf("%dm%02ds", secs/60, secs%60)
}

// actionIcon is the glyph of the action a task runs, read from its ID.
func (m Model) actionIcon(id string) string {
	switch {
	case strings.HasPrefix(id, "upgrade"), strings.HasPrefix(id, "batch-upgrade:"):
		return m.icons.Upgradable
	case strings.HasPrefix(id, "uninstall"), strings.HasPrefix(id, "zap:"):
		return m.icons.Stopped
	default:
		return m.icons.Refresh
	}
}

// opCovers is whether an operation is drawn over the main area. brew update is
// not: the panels stay readable while it runs, and the header names it.
func (m Model) opCovers() bool {
	return m.opState != nil && m.opState.TaskID != "brew-update"
}

// renderOperation is the Operation view: the action and the package, the
// elapsed time or the final state, the batch's progress when there is one, then
// the steps of the run with the last lines of each. When the room runs out the
// steps are cut from the top, so the latest output stays on screen.
func (m Model) renderOperation(width, height int) string {
	op := m.opState
	if op == nil {
		return ""
	}
	icon := op.Icon
	if icon == "" {
		icon = m.icons.Refresh
	}
	head := []string{
		style.AccentText.Render(presentation.WithIcon(icon, op.Title)),
		m.operationStatus(op, width),
	}
	if needs, ok := m.terminalRetry(); ok {
		if m.retryKeysOwnLine(width) {
			head = append(head, style.SubtleText.Render(operationRetryKeys))
		}
		head = append(head, style.SubtleText.Render("brew "+needs.Command))
	}
	if _, total := operationProgress(op); total > 0 {
		head = append(head, m.operationBar(op, width))
	}
	head = append(head, m.operationErrorLines(op, width, height-len(head)-1)...)
	head = append(head, "")

	room := max(0, height-len(head))
	body := m.operationBody(op, room)
	if len(body) > room {
		body = body[len(body)-room:]
	}
	return cutLines(strings.Join(append(head, body...), "\n"), width)
}

// operationStatus is the row under the title: the elapsed time while the run
// goes on, then the final state. A finished run ends with how to close it, and
// an error the row does not hold is under it (operationErrorLines). Every row ends with
// the y copy hint where the row holds it (withCopy).
func (m Model) operationStatus(op *Operation, width int) string {
	closeHint := style.SubtleText.Render(operationCloseHint)
	switch op.Status {
	case opSuccess:
		return withCopy(style.InstalledBadge.Render(presentation.WithIcon(m.icons.Installed,
			"Completed in "+formatElapsed(op.Ended.Sub(op.Started))))+closeHint, width)
	case opError:
		if _, ok := m.terminalRetry(); ok {
			return m.retryFailedRow(width)
		}
		text := "Failed"
		if m.errorFitsRow(op, width) {
			text += ": " + op.Err.Error()
		}
		return withCopy(style.ErrorBadge.Render(presentation.WithIcon(m.icons.Error, text))+closeHint, width)
	case opCancelled:
		return withCopy(style.SubtleText.Render("Cancelled")+closeHint, width)
	default:
		if op.Cancelling {
			return withCopy(style.SubtleText.Render("Cancelling… brew is cleaning up"), width)
		}
		return withCopy(style.SubtleText.Render("Running "+formatElapsed(time.Since(op.Started))+" · Esc to cancel"), width)
	}
}

// retryFailedRow is the failed row of a refusal that the retry runs in the
// terminal: "needs sudo", then the keys when the row holds them within width. The
// command is on the line under the row (renderOperation), and so are the keys
// when the row cannot hold them (retryKeysOwnLine).
func (m Model) retryFailedRow(width int) string {
	shown := style.ErrorBadge.Render(presentation.WithIcon(m.icons.Error, operationRetryFailure))
	if m.retryKeysOwnLine(width) {
		return withCopy(shown, width)
	}
	return withCopy(shown+style.SubtleText.Render(operationRetryHint), width)
}

// retryKeysOwnLine is whether the failed row of a retry is too narrow for its
// keys at width. Then the keys go on the line under the row, uncut.
func (m Model) retryKeysOwnLine(width int) bool {
	row := style.ErrorBadge.Render(presentation.WithIcon(m.icons.Error, operationRetryFailure)) +
		style.SubtleText.Render(operationRetryHint)
	return lipgloss.Width(row) > width
}

// errorFitsRow is whether the status row holds a failed run's whole error and the
// close hint. A copy, which has no width, always does.
func (m Model) errorFitsRow(op *Operation, width int) bool {
	text := op.Err.Error()
	if width < math.MaxInt && strings.Contains(text, "\n") {
		return false
	}
	return lipgloss.Width(presentation.WithIcon(m.icons.Error, "Failed: "+text)+operationCloseHint) <= width
}

// operationErrorLines is the whole error of a failed run whose status row does not
// hold it. room is the rows left for it and the output. It is empty when the output
// below shows all of it, as brew's own error is read from that output.
func (m Model) operationErrorLines(op *Operation, width, room int) []string {
	if op.Status != opError || op.Err == nil || m.errorFitsRow(op, width) {
		return nil
	}
	if _, retry := m.terminalRetry(); retry {
		return nil
	}
	text := strings.TrimSpace(op.Err.Error())
	if outputShowsError(op, text, width, room) {
		return nil
	}
	return wrapContent(style.ErrorText.Render(text), width)
}

// outputShowsError is whether the output view shows every line of an error uncut:
// they are its last lines, each fits the width, and all fit the room. A view of
// steps shows only the end of each step's output, so it never counts. The error's
// first line starts with the command, which the output does not have.
func outputShowsError(op *Operation, text string, width, room int) bool {
	want := strings.Split(text, "\n")
	if len(op.steps) > 0 || len(want) > room {
		return false
	}
	at := len(op.Lines) - 1
	for i := len(want) - 1; i >= 0; i-- {
		line := strings.TrimSpace(want[i])
		if line == "" {
			continue
		}
		for at >= 0 && strings.TrimSpace(op.Lines[at]) == "" {
			at--
		}
		if at < 0 {
			return false
		}
		shown := ansi.Strip(op.Lines[at])
		at--
		got := strings.TrimSpace(shown)
		if lipgloss.Width(shown) > width || got != line && (i > 0 || !strings.HasSuffix(line, ": "+got)) {
			return false
		}
	}
	return true
}

// withCopy ends a status row with the y copy hint where the row holds it within
// width. Where it does not, the row is returned as it is.
func withCopy(row string, width int) string {
	if !copyFits(row, width) {
		return row
	}
	return row + style.SubtleText.Render(operationCopyHint)
}

// copyFits is whether a status row has room for the y copy hint. The hint
// never cuts what the row shows without it, so a failed row whose text is cut
// to its close hint gets no copy hint.
func copyFits(row string, width int) bool {
	return lipgloss.Width(row)+lipgloss.Width(operationCopyHint) <= width
}

// newProgressBar is the batch's progress bar with no width or position yet.
// The Model keeps one, so its fill can spring from where it was.
func newProgressBar() progress.Model {
	return progress.New(
		progress.WithColors(style.AccentColor),
		progress.WithFillCharacters('━', '╌'),
		progress.WithoutPercentage(),
		progress.WithSpringOptions(anim.Frequency, anim.Damping),
	)
}

// operationBar is the batch's progress: a bar, then n/total. The bar draws
// the fill it is at: while it is moving that is its spring's position, and
// otherwise the batch's share, exactly. The count is always exact.
func (m Model) operationBar(op *Operation, width int) string {
	done, total := operationProgress(op)
	bar := m.opBar
	bar.SetWidth(max(10, min(operationBarWidth, width-12)))
	view := bar.ViewAs(float64(done) / float64(total))
	if m.motionOn && m.opBarOp == op && bar.IsAnimating() {
		view = bar.View()
	}
	return view + " " + style.SubtleText.Render(fmt.Sprintf("%d/%d", done, total))
}

// operationProgress is how many of a batch's packages are done, and how many
// there are. A batch reads its fixed counts. An upgrade of everything reads
// them from brew's output: the total is the N of every header that names the
// packages brew will upgrade (one per formula or cask upgrade, and one for the
// dependents of upgraded formulae; pinned packages are skipped and not named).
// A package is done once its own step has run. While the run goes on, the
// latest package step is taken as in progress, so the bar is never full before
// the run has finished. Until a header comes, the total is 0 and no bar shows.
func operationProgress(op *Operation) (done, total int) {
	if !op.Upgrades {
		return op.BatchDone, op.BatchTotal
	}
	begun := 0
	for _, s := range op.steps {
		if n, ok := upgradeHeaderCount(s.title); ok {
			total += n
		} else if isPackageUpgrade(s.title) {
			begun++
		}
	}
	switch {
	case op.Status == opSuccess:
		done = total
	case begun > 0:
		// The package in progress, or the one that failed, is not done.
		done = begun - 1
	}
	return min(max(0, done), total), total
}

// upgradeHeaderCount reads a header of brew's upgrade output that names packages
// to upgrade, and its N: "Upgrading N outdated package(s):" (formulae, then casks)
// and "Upgrading N dependent(s) of upgraded formula(e):".
func upgradeHeaderCount(title string) (int, bool) {
	if !strings.HasPrefix(title, "Upgrading ") || !isUpgradeHeader(title) {
		return 0, false
	}
	fields := strings.Fields(title)
	if len(fields) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(fields[1])
	return n, err == nil
}

// isUpgradeHeader is one of the headers upgradeHeaderCount reads.
func isUpgradeHeader(title string) bool {
	return strings.Contains(title, "outdated package") ||
		(strings.Contains(title, " dependent") && strings.Contains(title, "of upgraded"))
}

// isPackageUpgrade is a step that upgrades one package, "Upgrading bash" or
// "Upgrading firefox". A header is not one, and neither is a dependency that
// brew installs on the way, "Upgrading zsh dependency: ncurses (6.5)": that
// package is not in any header's count.
func isPackageUpgrade(title string) bool {
	return strings.HasPrefix(title, "Upgrading ") && !isUpgradeHeader(title) &&
		!strings.Contains(title, " dependency: ")
}

// operationBody is the step list of the run, from its last row back to at
// least room rows: each step with its mark, and the last lines of its output in
// the Muted role under it. With no steps, the raw output shows as it came. The
// rows are built from the end, so a render costs what it shows, not the run.
func (m Model) operationBody(op *Operation, room int) []string {
	var rows []string // newest row first, reversed below
	if len(op.steps) == 0 {
		for i := len(op.Lines) - 1; i >= 0 && len(rows) < room; i-- {
			if line := op.Lines[i]; strings.TrimSpace(line) != "" {
				rows = append(rows, style.SubtleText.Render(line))
			}
		}
		slices.Reverse(rows)
		return rows
	}
	muted := style.MutedText
	for i := len(op.steps) - 1; i >= 0 && len(rows) < room; i-- {
		s := op.steps[i]
		for j := len(s.output) - 1; j >= 0; j-- {
			rows = append(rows, "    "+muted.Render(s.output[j]))
		}
		rows = append(rows, m.stepMark(op, i == len(op.steps)-1)+" "+style.NormalItem.Render(s.title))
	}
	slices.Reverse(rows)
	return rows
}

// stepMark is the mark of a step: a finished step is ✔; the last step takes
// the state of the run, a one-cell spinner frame while it runs, ✗ on failure, ■
// when cancelled.
func (m Model) stepMark(op *Operation, last bool) string {
	switch {
	case !last:
		return style.SuccessText.Render(m.icons.Installed)
	case op.Status == opRunning:
		return style.AccentText.Render(spinner.MiniDot.Frames[m.stepFrame%len(spinner.MiniDot.Frames)])
	case op.Status == opError:
		return style.ErrorText.Render(m.icons.Error)
	case op.Status == opCancelled:
		return style.SubtleText.Render(m.icons.Stopped)
	default:
		return style.SuccessText.Render(m.icons.Installed)
	}
}
