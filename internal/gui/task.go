package gui

import "time"

// batchKey is one package of the Outdated batch: the name brew acts on, and
// whether it is a cask. A formula and a cask can share a name.
type batchKey struct {
	name string
	cask bool
}

type batchState struct {
	selected map[batchKey]bool
}

func newBatchState() *batchState {
	return &batchState{selected: make(map[batchKey]bool)}
}

// toggle flips the selection for k. A de-selection removes the key
// entirely: the map holds only actually-selected packages, so stale false
// entries can never fool iteration, count or select-all checks
// (r1 finding 1).
func (b *batchState) toggle(k batchKey) {
	if b.selected[k] {
		delete(b.selected, k)
	} else {
		b.selected[k] = true
	}
}

type mutationType int

const (
	mutInstall mutationType = iota
	mutUninstall
	mutReinstall
	mutUpgrade
	mutUpgradeAll
	mutZap
	mutFetch
)

// mutationID builds a unique-per-op task ID. Bare package names are not
// unique across concurrent tasks (a batch upgrade of "foo" plus a manual
// "foo" reinstall used to share an ID, corrupting the batch counter's
// membership map — r2 finding NEW-3), so every mutation is prefixed with
// its op type. Batch upgrades use the dedicated "batch-upgrade:" prefix
// so they can never collide with a manual mutation of the same package.
func mutationID(t mutationType, name string) string {
	switch t {
	case mutInstall:
		return "install:" + name
	case mutUninstall:
		return "uninstall:" + name
	case mutReinstall:
		return "reinstall:" + name
	case mutUpgrade:
		return "upgrade:" + name
	case mutUpgradeAll:
		return "upgrade-all"
	case mutZap:
		return "zap:" + name
	case mutFetch:
		return "fetch:" + name
	default:
		return "mutation:" + name
	}
}

type MutationResultMsg struct {
	Err    error
	Name   string
	Leaves []string
}

type opStatus int

const (
	opRunning opStatus = iota
	opSuccess
	opError
	opCancelled
)

type Operation struct {
	// Cancelling is set once a cancel was asked for: brew is cleaning up, and the
	// run is over only when its completion lands.
	Cancelling bool
	Title      string
	// TaskID and TaskTitle name the task the Operation runs, as the task
	// manager has them. A retry in the terminal reports under them.
	TaskID    string
	TaskTitle string
	// Icon is the glyph of the action the task runs.
	Icon  string
	Lines []string
	// steps is the step state of Lines, kept as each line arrives, so a render
	// reads it rather than parsing the output again (cr3 AC-02).
	steps  []opStep
	Status opStatus
	Err    error
	// Started and Ended bound the run; Ended is zero until it is done.
	Started time.Time
	Ended   time.Time
	// BatchDone and BatchTotal are the progress of a batch when BatchTotal is
	// more than 0. Upgrades says the progress is read from brew's output
	// instead, as an upgrade of everything reports it.
	BatchDone  int
	BatchTotal int
	Upgrades   bool
}

// AppendLine adds one line of output, updating the step state with it. Past
// operationMaxLines lines, the oldest are dropped.
func (o *Operation) AppendLine(line string) {
	o.steps = addStepLine(o.steps, line)
	o.Lines = append(o.Lines, line)
	if n := len(o.Lines) - operationMaxLines; n > 0 {
		o.Lines = o.Lines[n:]
	}
}

func (o *Operation) Running() bool {
	return o.Status == opRunning
}

func (o *Operation) Done() bool {
	return o.Status != opRunning
}
