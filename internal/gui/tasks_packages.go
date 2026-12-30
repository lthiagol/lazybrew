package gui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/modal"
	"lazybrew/internal/gui/task"
)

func (m *Model) executeSearch(query string) tea.Cmd {
	m.panels[PanelSearch].loading = true
	m.panels[PanelSearch].err = nil
	// Reset the cursor: a new search with fewer results used to leave a
	// stale out-of-range selection behind (r1 finding 30).
	m.panels[PanelSearch].selected = 0
	// The info of the last search is no longer shown, and a read still out for it
	// is dropped on landing (FB10).
	m.searchGen++
	m.searchInfo, m.searchInfoErr = nil, nil
	gen, marks := m.searchGen, m.remarkGen

	return func() tea.Msg {
		results, err := boundedRead(brewSearchTimeout, "search", func(ctx context.Context) ([]brew.SearchResult, error) {
			results, err := m.client.Search.Search(ctx, query)
			if err != nil {
				return nil, err
			}
			return markInstalled(ctx, m.client, results), nil
		})
		if err != nil {
			return SearchDoneMsg{Err: err, gen: gen}
		}
		return SearchDoneMsg{Results: searchItems(results), Raw: results, gen: gen, marks: marks}
	}
}

// searchItems is the name of each row the Search panel shows. The row itself
// is drawn from its SearchResult (searchCells), so the items hold no text.
func searchItems(results []brew.SearchResult) []string {
	items := make([]string, len(results))
	for i, r := range results {
		items[i] = r.Name
	}
	return items
}

// remarkSearch re-reads the installed lists and sets the marks on the rows the
// Search panel shows, without a new search. The refresh of a write that changed
// the installed packages starts it, after the refresh invalidated the lists, so
// the re-mark shares their read. writeEnded has already counted the re-mark.
func (m *Model) remarkSearch() tea.Cmd {
	if len(m.searchResults) == 0 {
		return nil
	}
	return tea.Batch(m.remarkRows(), m.rereadSearchInfo())
}

// remarkRows is remarkSearch without the info pane.
func (m *Model) remarkRows() tea.Cmd {
	if len(m.searchResults) == 0 {
		return nil
	}
	gen := m.remarkGen
	rows := slices.Clone(m.searchResults)
	client := m.client
	return func() tea.Msg {
		marked, err := boundedRead(brewReadTimeout, "installed", func(ctx context.Context) ([]brew.SearchResult, error) {
			return markInstalled(ctx, client, rows), nil
		})
		if err != nil {
			return SearchMarksMsg{gen: gen}
		}
		return SearchMarksMsg{Results: marked, gen: gen}
	}
}

// rereadSearchInfo reads the info pane again after a write: it holds what brew
// said before. The pane keeps its text until the read lands. Info that no read
// can replace (another panel is active, or the cursor has left its row) is
// dropped.
func (m *Model) rereadSearchInfo() tea.Cmd {
	if !m.hasSearchInfo() {
		return nil
	}
	row, ok := m.selectedSearchRow()
	held := m.searchInfoRow
	if ok && m.activePanel == PanelSearch && row.Name == held.Name && row.IsCask == held.IsCask {
		return m.fetchSelectedSearchInfo()
	}
	m.searchInfo, m.searchInfoErr = nil, nil
	return nil
}

// markInstalled sets Installed on the search rows from the installed formula
// and cask lists. A list that cannot be read says nothing about its rows, so
// they keep the marks they have: the rows keep their types and the search
// still succeeds.
func markInstalled(ctx context.Context, client *brew.Client, results []brew.SearchResult) []brew.SearchResult {
	formulae, ferr := client.Formulae.List(ctx)
	casks, cerr := client.Casks.List(ctx)
	if ferr != nil {
		formulae = nil
	}
	if cerr != nil {
		casks = nil
	}
	marked := brew.MarkInstalled(slices.Clone(results), formulae, casks)
	for i, r := range results {
		if (ferr != nil && r.IsFormula) || (cerr != nil && r.IsCask) {
			marked[i].Installed = r.Installed
		}
	}
	return marked
}

// selectedSearchRow is the Search row under the cursor, if there is one.
func (m Model) selectedSearchRow() (brew.SearchResult, bool) {
	i := m.panels[PanelSearch].selected
	if i < 0 || i >= len(m.searchResults) {
		return brew.SearchResult{}, false
	}
	return m.searchResults[i], true
}

func (m *Model) fetchSelectedSearchInfo() tea.Cmd {
	if m.activePanel != PanelSearch || m.panels[PanelSearch].selected >= len(m.searchResults) {
		return nil
	}
	r := m.searchResults[m.panels[PanelSearch].selected]
	// A name can be both a formula and a cask, so the row's own kind goes to
	// brew (LB-19). A row of unknown type keeps the no-flag call.
	args := []string{"info", "--json=v2"}
	switch {
	case r.IsCask:
		args = append(args, "--cask")
	case r.IsFormula:
		args = append(args, "--formula")
	}
	args = append(args, r.Name)
	name, isCask, gen, marks := r.Name, r.IsCask, m.searchGen, m.remarkGen
	client := m.client
	m.logOnlyReads++
	return func() tea.Msg {
		output, err := boundedRead(brewSearchTimeout, "info", func(ctx context.Context) ([]byte, error) {
			return client.Runner.Execute(ctx, args...)
		})
		if err != nil {
			return SearchInfoLoadedMsg{Err: searchInfoErr(err), Name: name, isCask: isCask, gen: gen, marks: marks}
		}
		return SearchInfoLoadedMsg{Content: string(output), Name: name, isCask: isCask, gen: gen, marks: marks}
	}
}

// searchInfoWanted is whether an info read landing is for the search and the row
// the cursor is on now. A read for a row the cursor has left, or for a search
// that has since run, is stale and is dropped (FB10). The row's kind is part of
// the match, so a formula's read does not land on the cask of the same name (D1).
// With no row selected the zero row's empty name is the one that matches.
func (m Model) searchInfoWanted(msg SearchInfoLoadedMsg) bool {
	r, _ := m.selectedSearchRow()
	return msg.gen == m.searchGen && msg.Name == r.Name && msg.isCask == r.IsCask
}

// packageWriter is the write side brew has for one kind of package. Formulae
// and casks both have it, so a mutation picks its writer once.
type packageWriter interface {
	Install(ctx context.Context, name string) (<-chan string, <-chan error)
	Uninstall(ctx context.Context, name string) (<-chan string, <-chan error)
	Reinstall(ctx context.Context, name string) (<-chan string, <-chan error)
	Upgrade(ctx context.Context, name string) (<-chan string, <-chan error)
}

// mutTarget is the package a mutation acts on, captured when the action is
// asked. The confirm runs on it whatever the cursor, panel or lists did while
// the dialog (or the dependency check before it) was up (LB-47).
type mutTarget struct {
	mutType mutationType
	// label is the verb the task is titled with.
	label string
	name  string
	// writeName is what brew is given: the full name of a tap formula, else
	// name (see panelData.writeNameAt).
	writeName string
	isCask    bool
	panel     PanelID
}

// selectedTarget is the target of mutType on the selected row of the active
// panel; ok is false when no row is selected.
func (m Model) selectedTarget(mutType mutationType, label string) (mutTarget, bool) {
	active := m.panels[m.activePanel]
	name := active.selectedName()
	if name == "" {
		return mutTarget{}, false
	}
	// Casks must route to the cask writer whether the action starts from
	// Search or from the Casks panel itself (r2 finding NEW-4). Search
	// results can be casks too (r1 finding 12): the row's own flag decides.
	// Outdated lists the formulae, then the casks.
	isCask := false
	switch m.activePanel {
	case PanelCasks:
		isCask = true
	case PanelOutdated:
		isCask = active.selectedOutdatedCask() != nil
	case PanelSearch:
		if r, ok := m.selectedSearchRow(); ok {
			isCask = r.IsCask
		}
	}
	return mutTarget{
		mutType:   mutType,
		label:     label,
		name:      name,
		writeName: active.writeNameAt(active.selected),
		isCask:    isCask,
		panel:     m.activePanel,
	}, true
}

func (m Model) doMutation(tg mutTarget) (tea.Model, tea.Cmd) {
	mutType, name := tg.mutType, tg.name
	if name == "" {
		return m, nil
	}

	title := tg.label + " " + name
	pkgName := tg.writeName
	if mutType == mutUpgradeAll {
		title = "Upgrading all packages"
		pkgName = ""
	}

	// Task IDs must be unique: the batch counter keys on them, and two
	// concurrent tasks sharing a bare package name would cross-talk
	// (r2 finding NEW-3). Prefix every mutation with its op type.
	taskID := mutationID(mutType, pkgName)

	var writer packageWriter = m.client.FormulaeWrite
	if tg.isCask {
		writer = m.client.CasksWrite
	}
	client := m.client

	t := streamTask(taskID, title, func(ctx context.Context) (<-chan string, <-chan error) {
		var ch <-chan string
		var errCh <-chan error

		switch mutType {
		case mutInstall:
			ch, errCh = writer.Install(ctx, pkgName)
		case mutUninstall:
			ch, errCh = writer.Uninstall(ctx, pkgName)
		case mutReinstall:
			ch, errCh = writer.Reinstall(ctx, pkgName)
		case mutUpgrade:
			ch, errCh = writer.Upgrade(ctx, pkgName)
		case mutUpgradeAll:
			ch, errCh = client.FormulaeWrite.Upgrade(ctx, "")
		case mutZap:
			ch, errCh = client.CasksWrite.Zap(ctx, pkgName)
		case mutFetch:
			kind := "--formula"
			if tg.isCask {
				kind = "--cask"
			}
			ch, errCh = client.Runner.ExecuteStream(ctx, "fetch", kind, pkgName)
		}
		return ch, errCh
	})

	c := m.enqueue(t)
	return m, c
}

func (m Model) batchUpgrade() (tea.Model, tea.Cmd) {
	panel := m.panels[PanelOutdated]
	if len(m.batch.selected) == 0 {
		// The selection can drain while the confirm modal is open: a
		// refresh delivered in between clears it (r4 finding R4-2), and
		// confirming then used to end in a silent dead-end after the
		// modal promised N upgrades (r5 finding R5-1).
		c := m.setToast("No selected packages are still in the Outdated list", modal.ToastWarning)
		return m, c
	}

	type batchItem struct {
		name      string
		writeName string
		isCask    bool
	}
	names := make([]batchItem, 0, len(m.batch.selected))

	// Walk the full Outdated list in list order, and take each package whose
	// key is selected. Tasks then run in list order, and the rows shown never
	// change which packages are upgraded. A key with no row is skipped.
	for _, f := range panel.fullFormulae() {
		if f.Name == "" || !m.batch.selected[batchKey{name: formulaWriteName(f)}] {
			continue
		}
		names = append(names, batchItem{f.Name, formulaWriteName(f), false})
	}
	for _, c := range panel.fullCasks() {
		if c.Name == "" || !m.batch.selected[batchKey{name: c.Name, cask: true}] {
			continue
		}
		names = append(names, batchItem{c.Name, c.Name, true})
	}

	m.batch.selected = make(map[batchKey]bool)
	m.batchIDs = make(map[string]int, len(names))

	// Batch task IDs carry a per-batch sequence number: a task queued
	// from a superseded batch used to share "batch-upgrade:<name>" with
	// the new batch and decrement its counter early (r4 finding R4-4).
	m.batchSeq++
	batchPrefix := fmt.Sprintf("batch-upgrade:%d:", m.batchSeq)

	// Enqueue errors must surface: silently dropping tasks while still
	// counting them made the progress counter lie about the batch
	// (r1 finding 14).
	enqueued := 0
	queueFull := false
	// started is the first Enqueue's result. Only EnqueueStarted lets this
	// batch call RunNext: behind a running task, or one done but not yet
	// handled (FC2), the batch waits for that task's completion to start it
	// (D1). RunNext here would clear the done task before its completion lands.
	started := false
	client := m.client
	for _, n := range names {
		name := n.name
		writeName := n.writeName
		isCask := n.isCask

		t := streamTask(batchPrefix+writeName, "Upgrade "+name, func(ctx context.Context) (<-chan string, <-chan error) {
			if isCask {
				return client.CasksWrite.Upgrade(ctx, writeName)
			}
			return client.FormulaeWrite.Upgrade(ctx, writeName)
		})

		res, err := m.tasks.Enqueue(t)
		if err != nil {
			queueFull = true
			break
		}
		if enqueued == 0 {
			started = res == task.EnqueueStarted
		}
		enqueued++
		// Track the batch by the task's (prefixed) ID, counting
		// occurrences: a formula and a cask can share a name, and a bool
		// set collapsed them into one entry, stranding the counter above
		// zero when the second duplicate completed (r3 finding R3-2).
		m.batchIDs[batchPrefix+writeName]++
	}
	m.batchCount = enqueued
	m.batchTotal = enqueued

	if enqueued == 0 {
		if queueFull {
			// The very first enqueue hit a full queue: without a toast
			// the batch silently did nothing — no feedback, no RunNext
			// (r3 finding R3-1).
			c := m.setToast("Queue full: no batch tasks could be enqueued", modal.ToastWarning)
			return m, c
		}
		// Every selected index fell out of range (a refresh rewrote the
		// Outdated list between selection and confirm): the modal
		// promised N upgrades, so silence would be a dead-end
		// (r4 finding R4-2).
		c := m.setToast("No selected packages are still in the Outdated list", modal.ToastWarning)
		return m, c
	}
	if queueFull {
		// The queued batch tasks are parked waiting for a RunNext: without
		// it the whole batch silently stalls until the user triggers some
		// other mutation (r2 finding NEW-1). Behind a running task, the
		// completion's RunNext starts them (D1).
		c := m.setToast(
			fmt.Sprintf("Queue full: batch limited to %d of %d packages", enqueued, len(names)),
			modal.ToastWarning,
		)
		if !started {
			return m, c
		}
		return m, tea.Batch(
			c,
			m.tasks.RunNext(),
		)
	}

	if !started {
		c := m.setToast("Queued behind running task", modal.ToastInfo)
		return m, c
	}
	return m, m.tasks.RunNext()
}

type pkgInfo struct {
	Name        string
	Version     string
	Type        string
	Bottled     bool
	Installed   bool
	InstallPath string
	License     string
	Description string
	Homepage    string
	// Groups are the dependency lists of the package, each under its heading.
	Groups  []depGroup
	Caveats string
}

// searchInfoErr is the error the search pane shows for a failed `brew info`.
// brew's exit error carries only the exit code, so the error is the "Error:"
// line of its stderr, as brew printed it.
func searchInfoErr(err error) error {
	var exit *brew.BrewExitError
	if !errors.As(err, &exit) {
		return err
	}
	for _, line := range strings.Split(exit.Stderr, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "Error:") {
			return errors.New(line)
		}
	}
	return err
}

// infoParseError is a search info payload that brew sent and that did not
// decode. The pane shows it as a parse error; brew's own errors show as brew
// wrote them.
type infoParseError struct{ err error }

func (e infoParseError) Error() string { return "Parse error: " + e.err.Error() }

// parseSearchInfo decodes the info payload of a search result.
func parseSearchInfo(raw string) (*pkgInfo, error) {
	info, err := parsePackageInfo(raw)
	if err != nil {
		return nil, infoParseError{err}
	}
	return info, nil
}

func parsePackageInfo(rawJSON string) (*pkgInfo, error) {
	formulae, casks, err := brew.ParseInfo([]byte(rawJSON))
	if err != nil {
		return nil, err
	}
	if len(formulae) > 0 {
		f := formulae[0]
		return &pkgInfo{
			Name:    f.Name,
			Version: f.Version,
			Type:    "formula",
			Bottled: f.Bottled,
			// parseFormula sets InstalledOn only from an installed entry, so a
			// set time means installed even when neither install flag is.
			Installed:   !f.InstalledOn.IsZero(),
			InstallPath: f.InstallPath,
			License:     f.License,
			Description: f.Description,
			Homepage:    f.Homepage,
			Groups: []depGroup{
				{heading: "Runtime", names: f.Dependencies, check: depFormula, tap: f.Tap},
				{heading: "Build", names: f.BuildDeps, check: depFormula, tap: f.Tap},
			},
			Caveats: f.Caveats,
		}, nil
	}
	if len(casks) > 0 {
		c := casks[0]
		return &pkgInfo{
			Name:        c.Name,
			Version:     c.Version,
			Type:        "cask",
			Installed:   len(c.Installed) > 0,
			Description: c.Description,
			Homepage:    c.Homepage,
			Groups: []depGroup{
				{heading: "Formulae", names: c.DependsOnFormulae, check: depFormula, tap: c.Tap},
				{heading: "Casks", names: c.DependsOnCasks, check: depCask, tap: c.Tap},
				{heading: "Requirements", names: c.Requirements, check: depNone},
			},
		}, nil
	}
	return nil, fmt.Errorf("no package info found")
}

// togglePin pins/unpins the selected formula. Both the write name and the
// pinned state come from the selected row itself: a tap formula is written
// by its full name, and a core formula of the same short name must not
// decide its state (LB-54). The row is read by index, the same index
// nameAt uses, so the leaves filter cannot desync them (r1 finding 13).
// Casks are not offered pinning — `brew pin` is formula-only.
func (m Model) togglePin() (tea.Model, tea.Cmd) {
	panel := m.panels[PanelFormulae]
	name := panel.selectedName()
	if name == "" {
		return m, nil
	}
	writeName := panel.writeNameAt(panel.selected)

	pinned := false
	if f := panel.selectedFormula(); f != nil {
		pinned = f.Pinned
	}

	client := m.client
	t := errTask("pin:"+writeName, "Toggle pin "+name, func(ctx context.Context) error {
		if pinned {
			return client.FormulaeWrite.Unpin(ctx, writeName)
		}
		return client.FormulaeWrite.Pin(ctx, writeName)
	})

	c := m.enqueue(t)
	return m, c
}

func (m Model) confirmUninstall(mutType mutationType) (tea.Model, tea.Cmd) {
	label := "Uninstall"
	if mutType == mutZap {
		label = "Zap"
	}
	target, ok := m.selectedTarget(mutType, label)
	if !ok {
		return m, nil
	}
	name := target.name
	if m.activePanel == PanelSearch {
		r, ok := m.selectedSearchRow()
		if !ok || mutType == mutZap && !r.IsCask {
			return m, nil
		}
		if !r.Installed {
			cmd := m.setToast(name+" is not installed", modal.ToastInfo)
			return m, cmd
		}
	}

	message := "Uninstall " + name + "? This cannot be undone."
	if mutType == mutZap {
		message = "Zap " + name + "? This will remove ALL associated files and preferences."
	}
	zap := mutType == mutZap
	kind := mutationKind(mutType)

	// Every confirm takes a number, so a check still in flight for an earlier
	// dialog cannot answer this one (or a dialog opened after it).
	m.depCheckGen++
	m.pendingAction = "uninstall"
	m.pendingTarget = target

	// Only formulae have dependents, so a cask's confirm does not ask brew for
	// them (Q4): brew uses has no answer for a cask, and its dialog opens ready.
	if target.isCask {
		m.activeModal = modal.NewConfirmModal(kind, label, message).WithDetail(removalDetail(name, zap, nil, nil))
		return m, m.activeModal.Init()
	}

	// The dialog opens at once and waits for brew uses, which takes seconds;
	// y is ignored until the check lands (DepCheckMsg).
	gen := m.depCheckGen
	m.activeModal = modal.NewConfirmModal(kind, label, message).WithPending("Checking what depends on " + name + "…")
	client := m.client

	return m, func() tea.Msg {
		uses, err := boundedRead(brewReadTimeout, "uses", func(ctx context.Context) ([]string, error) {
			return client.Formulae.Uses(ctx, target.writeName)
		})
		text := message
		if len(uses) > 0 {
			var b strings.Builder
			b.WriteString(text + "\n\nThe following depend on " + name + ":")
			for _, u := range uses {
				b.WriteString("\n  " + u)
			}
			text = b.String()
		}
		// A failed dependency check must not look like "nothing depends on
		// this package": the user still gets the confirm dialog, but it says
		// the check did not complete and the list may be incomplete.
		var timeoutErr *brew.TimeoutError
		switch {
		case errors.As(err, &timeoutErr):
			text += "\n\nDependency check timed out after " + timeoutErr.Timeout.String() +
				" — the list of packages that depend on " + name + " may be incomplete."
		case err != nil:
			text += "\n\nDependency check failed: " + checkFailure(err) +
				" — other packages may depend on " + name + "."
		}
		return DepCheckMsg{
			gen:     gen,
			Target:  target,
			Message: text,
			Kind:    kind,
			Detail:  removalDetail(name, zap, uses, err),
		}
	}
}

// checkFailure is why a dependency check failed: brew's stderr line when brew
// gave one, else the error itself.
func checkFailure(err error) string {
	var exit *brew.BrewExitError
	if errors.As(err, &exit) {
		if line := brewMessage(exit.Stderr); line != "" {
			return line
		}
	}
	return err.Error()
}

// removalDetail is the subtle line under an uninstall or zap question: what
// goes, and how many installed packages depend on it. A check that did not
// complete says the count is unknown rather than zero.
func removalDetail(name string, zap bool, uses []string, err error) string {
	what := "removes " + name
	if zap {
		what = "removes " + name + " and all its files and preferences"
	}
	var timeoutErr *brew.TimeoutError
	switch {
	case errors.As(err, &timeoutErr):
		return what + "; dependents unknown (check timed out)"
	case err != nil:
		return what + "; dependents unknown (check failed)"
	case len(uses) == 1:
		return what + "; 1 package depends on it, so brew may refuse"
	case len(uses) > 1:
		return fmt.Sprintf("%s; %d packages depend on it, so brew may refuse", what, len(uses))
	}
	return what
}

// mutationDetail is the consequence line under a package mutation's question.
func mutationDetail(mutType mutationType, name string) string {
	switch mutType {
	case mutInstall:
		return "Installs " + name + " from Homebrew."
	case mutReinstall:
		return "Installs " + name + " again at its current version."
	case mutUpgrade:
		return "Installs the newest version of " + name + "."
	case mutUpgradeAll:
		return "Installs the newest version of every outdated package."
	default:
		return ""
	}
}

func (m Model) confirmMutation(mutType mutationType, label string) (tea.Model, tea.Cmd) {
	target, ok := m.selectedTarget(mutType, label)
	if !ok {
		return m, nil
	}
	name := target.name

	actionLabel := label
	confirmLabel := label + " " + name
	message := confirmLabel + "?"
	if mutType == mutUpgradeAll {
		actionLabel = "Upgrade All"
		message = "Upgrade all packages?"
	} else if mutType == mutReinstall {
		message = "Reinstall " + name + "?"
	}

	m.pendingAction = "mutation"
	m.pendingTarget = target
	modal := modal.NewConfirmModal(mutationKind(mutType), actionLabel, message).
		WithDetail(mutationDetail(mutType, name))
	m.activeModal = modal
	return m, m.activeModal.Init()
}

// mutationKind is the action kind of a package mutation's confirm dialog.
func mutationKind(mutType mutationType) modal.ActionKind {
	switch mutType {
	case mutUninstall, mutZap:
		return modal.ActionDanger
	case mutInstall:
		return modal.ActionInstall
	case mutUpgrade, mutUpgradeAll, mutReinstall:
		return modal.ActionUpgrade
	default:
		return modal.ActionNeutral
	}
}

func (m Model) confirmBatchUpgrade() (tea.Model, tea.Cmd) {
	// Count only actually-selected entries: deselection removes the key,
	// but stay defensive against stale false entries (r1 finding 1).
	n := 0
	for _, sel := range m.batch.selected {
		if sel {
			n++
		}
	}
	message := "Upgrade " + strconv.Itoa(n) + " selected packages?"
	detail := "Installs the newest version of each selected package."
	// The batch upgrades every selected package, the ones the filter hides too:
	// the detail says how many of them are not on screen.
	if hidden := m.hiddenBatchSelected(n); hidden > 0 {
		detail += " Includes " + strconv.Itoa(hidden) + " hidden by the filter."
	}

	m.pendingAction = "batch-upgrade"
	modal := modal.NewConfirmModal(modal.ActionUpgrade, "Batch Upgrade", message).
		WithDetail(detail)
	m.activeModal = modal
	return m, m.activeModal.Init()
}

// hiddenBatchSelected is how many of the n selected packages the filter hides
// from the Outdated list. Without a filter every selected package is shown.
func (m Model) hiddenBatchSelected(n int) int {
	p := m.panels[PanelOutdated]
	if !p.narrowed() {
		return 0
	}
	shown := 0
	for i := range p.items {
		if k, ok := p.batchKeyAt(i); ok && m.batch.selected[k] {
			shown++
		}
	}
	return n - shown
}

// logOnlyReadLanded counts down logOnlyReads, for every landing, stale ones too.
func (m *Model) logOnlyReadLanded() {
	m.logOnlyReads = max(0, m.logOnlyReads-1)
}

func (m Model) toggleLeaves() (tea.Model, tea.Cmd) {
	m.logOnlyReads++
	return m, func() tea.Msg {
		leaves, err := boundedRead(brewReadTimeout, "leaves", func(ctx context.Context) ([]string, error) {
			return m.client.Formulae.Leaves(ctx)
		})
		if err != nil {
			return MutationResultMsg{Name: "leaves", Err: err}
		}
		return MutationResultMsg{Name: "leaves", Leaves: leaves}
	}
}

// packagesReload is the quiet refresh after a package write fails or is
// cancelled: it may have changed what is installed (an upgrade that fails on one
// package after upgrading the rest), so the lists are read again, with no "Data
// refreshed" toast over the error (FB4).
func (m *Model) packagesReload(id string) tea.Cmd {
	if !isPackageWrite(id) {
		return nil
	}
	return func() tea.Msg { return RefreshMsg{Quiet: true, Task: id} }
}

// taskPanels are the panels a refresh reads again after the task with this ID
// ends: the ones the task can change. Status is always read and is not listed.
// "" is a full refresh (R, the auto-refresh tick). nil is a task that changes
// nothing brew reads, so it starts no refresh.
//
// Most writes can change every list: a formula can carry a service, brew adds
// and drops trust entries as it installs and uninstalls, and it skips the
// packages and services of a tap that is not trusted. Only the tasks named here
// are known to change less.
func taskPanels(id string) []PanelID {
	switch {
	case id == "brewfile-dump" || id == "brewfile-check" || id == "brewfile-list" || strings.HasPrefix(id, "fetch:"):
		return nil
	case id == "brew-update":
		// Brew's metadata changes, not the services.
		return []PanelID{PanelFormulae, PanelCasks, PanelOutdated, PanelTaps}
	case id == "cleanup" || id == "autoremove":
		return []PanelID{PanelFormulae, PanelCasks, PanelOutdated, PanelServices}
	case strings.HasPrefix(id, "pin:"):
		return []PanelID{PanelFormulae, PanelOutdated}
	case isServiceTask(id):
		return []PanelID{PanelServices}
	}
	return refreshablePanels
}

// refreshablePanels are the panels a refresh reads from brew.
var refreshablePanels = []PanelID{PanelFormulae, PanelCasks, PanelOutdated, PanelTaps, PanelServices}

// installedChanged is whether a refresh with these panels reads the installed
// lists again, which the Search marks are read from.
func installedChanged(panels []PanelID) bool {
	return slices.Contains(panels, PanelFormulae) || slices.Contains(panels, PanelCasks)
}

// isPackageWrite is whether a task changes which packages are installed.
func isPackageWrite(id string) bool {
	switch id {
	case "upgrade-all", "cleanup", "autoremove", "brewfile-install", "brewfile-cleanup":
		return true
	}
	for _, prefix := range []string{"install:", "uninstall:", "reinstall:", "upgrade:", "zap:", "batch-upgrade:", "pin:"} {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return false
}

// writeEnded is what the end of a task leaves behind beyond its reads, whatever
// its result. A brewfile install or cleanup can add taps and start services, so
// the update and services cache groups go. A package write makes a vulns report
// old, also one whose check still runs; a pin changes no version, so it does not.
// A write that can change the installed lists makes the Search marks read before
// it stale: the re-mark counter goes up now, so a search that lands before the
// refresh sees it.
func (m *Model) writeEnded(id string) {
	m.doctorForced = false
	if id == "brewfile-install" || id == "brewfile-cleanup" {
		m.invalidateCacheGroup("update")
		m.invalidateCacheGroup("services")
	}
	if installedChanged(taskPanels(id)) {
		m.remarkGen++
	}
	if isPackageWrite(id) && !strings.HasPrefix(id, "pin:") {
		m.vulns.stale = true
	}
}
