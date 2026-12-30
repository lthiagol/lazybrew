package gui

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
)

// brewCalls is the brew calls a test's runner has seen. Reads run in parallel,
// so the calls are kept under a lock.
type brewCalls struct {
	mu    sync.Mutex
	calls [][]string
}

func (c *brewCalls) record(args []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, args)
}

func (c *brewCalls) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

// made is whether one of the calls has want among its arguments.
func (c *brewCalls) made(want string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.ContainsFunc(c.calls, func(args []string) bool { return slices.Contains(args, want) })
}

// recordingModel is a Model whose brew calls are recorded in calls.
func recordingModel(calls *brewCalls) *Model {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		calls.record(args)
		return []byte{}, nil
	}
	return New(brew.NewClient(r), testConfig())
}

// settleCmds runs cmd and the commands of the batches it returns. A command
// that does not finish in 200 ms (a toast's timer) is not waited for.
func settleCmds(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(200 * time.Millisecond):
		return nil
	}
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return []tea.Msg{msg}
	}
	var out []tea.Msg
	for _, c := range batch {
		out = append(out, settleCmds(c)...)
	}
	return out
}

// settleWrite delivers msg, the end of a task or of a sudo retry, then what that
// starts: the refresh it asks for, and the reads of the refresh, landed as the
// program would land them.
func settleWrite(m *Model, msg tea.Msg) *Model {
	nm, cmd := m.Update(msg)
	m = modelOf(nm)
	for _, got := range settleCmds(cmd) {
		nm, next := m.Update(got)
		m = modelOf(nm)
		for _, landing := range settleCmds(next) {
			nm, _ = m.Update(landing)
			m = modelOf(nm)
		}
	}
	return m
}

// A write that fails or is cancelled reads the installed formulae and casks
// again, and the refresh it starts is quiet: no "Data refreshed" over the error.
func TestEndedPackageWritesReadTheListsAgain(t *testing.T) {
	boom := errors.New("exit 1")
	cases := []struct {
		id  string
		err error
	}{
		{"pin:wget", boom},
		{"pin:wget", context.Canceled},
		{"brewfile-install", boom},
		{"brewfile-install", context.Canceled},
		{"brewfile-cleanup", boom},
	}
	for _, tc := range cases {
		var calls brewCalls
		m := settleWrite(recordingModel(&calls), TaskCompletedMsg{ID: tc.id, Title: "T", Err: tc.err})
		if !calls.made("--installed") {
			t.Errorf("%s (%v): the lists were not read again, brew calls %d", tc.id, tc.err, calls.count())
		}
		if lastToast(m) == "Data refreshed" {
			t.Errorf("%s (%v): the quiet refresh ended in \"Data refreshed\"", tc.id, tc.err)
		}
	}
}

// A failed sudo retry reads the lists again too, and keeps its error toast.
func TestFailedSudoRetryReadsTheListsAgain(t *testing.T) {
	var calls brewCalls
	m := settleWrite(recordingModel(&calls), SudoRunDoneMsg{
		ID: "upgrade:wget", Title: "Upgrade wget", Args: []string{"upgrade", "wget"},
		Err: errors.New("exited with status 1"),
	})
	if !calls.made("--installed") {
		t.Errorf("the lists were not read again after a failed sudo retry, brew calls %d", calls.count())
	}
	if got := lastToast(m); got != "Upgrade wget: exited with status 1" {
		t.Errorf("toast = %q, want the error toast", got)
	}
}

// A brewfile dump, check or list changes nothing, so its failure reads nothing.
func TestFailedBrewfileReadWritesNothing(t *testing.T) {
	for _, id := range []string{"brewfile-dump", "brewfile-check", "brewfile-list"} {
		for _, err := range []error{errors.New("exit 1"), context.Canceled} {
			var calls brewCalls
			m := settleWrite(recordingModel(&calls), TaskCompletedMsg{ID: id, Title: "T", Err: err})
			if n := calls.count(); n != 0 {
				t.Errorf("%s (%v) read brew again: %d calls", id, err, n)
			}
			if lastToast(m) == "Data refreshed" {
				t.Errorf("%s (%v) ended in \"Data refreshed\"", id, err)
			}
		}
	}
}

// brew bundle install and cleanup can add taps and start services, so the update
// group goes when either ends, whatever the result.
func TestBrewfileInstallAndCleanupDropTheUpdateGroup(t *testing.T) {
	for _, id := range []string{"brewfile-install", "brewfile-cleanup"} {
		for _, err := range []error{nil, errors.New("exit 1"), context.Canceled} {
			var calls brewCalls
			m := recordingModel(&calls)
			m.client.Cache.Set(brew.KeyTapsList, "stale")
			m.client.Cache.Set(brew.KeyDoctorResult, "stale")
			_, _ = m.Update(TaskCompletedMsg{ID: id, Title: "T", Err: err})
			if _, ok := m.client.Cache.Get(brew.KeyTapsList); ok {
				t.Errorf("%s (%v) kept the taps list in the cache", id, err)
			}
			if _, ok := m.client.Cache.Get(brew.KeyDoctorResult); ok {
				t.Errorf("%s (%v) kept the doctor result in the cache", id, err)
			}
		}
	}
}

// The dashboard's count follows a panel's reload with the preload off too.
func TestDashboardCountFollowsAReloadWithoutPreload(t *testing.T) {
	cfg := testConfig()
	cfg.GUI.Preload = false
	m := New(brew.NewClient(brewtest.NewMockRunner()), cfg)
	started := []brew.Service{{Name: "redis", Status: brew.ServiceStarted}}
	m = updateModel(m, DataLoadedMsg{PanelID: PanelServices, Items: []string{"redis"}, Services: started})
	if m.status.ServicesStarted != 1 {
		t.Fatalf("started = %d, want 1", m.status.ServicesStarted)
	}
	m = updateModel(m, DataLoadedMsg{PanelID: PanelServices, Items: []string{"redis"}, Services: []brew.Service{{Name: "redis"}}})
	if m.status.ServicesStarted != 0 {
		t.Fatalf("after the stop, started = %d, want 0", m.status.ServicesStarted)
	}
}

// infoRunner answers brew info and counts the calls for one package.
func infoRunner(reads *int) *brewtest.MockRunner {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "info" {
			*reads++
		}
		return []byte(`{"formulae":[{"name":"foo"}],"casks":[]}`), nil
	}
	r.ExecuteJSONFn = func(_ context.Context, result any, _ ...string) error {
		return jsonInto(result, `{"formulae": [], "casks": []}`)
	}
	return r
}

// searchWithInfo is Search on an alias of foo: brew info answers with foo.
func searchWithInfo(reads *int) *Model {
	m := New(brew.NewClient(infoRunner(reads)), testConfig())
	m.activePanel = PanelSearch
	m.searchResults = []brew.SearchResult{{Name: "foo-alias", IsFormula: true}}
	m.panels[PanelSearch].items = []string{"foo-alias"}
	return m
}

func runAll(m *Model, cmd tea.Cmd) *Model {
	for _, msg := range drainCmds(cmd) {
		m = updateModel(m, msg)
	}
	return m
}

// A write makes the info pane old: it is read again, or dropped when Search is
// not the active panel.
func TestWriteReadsTheSearchInfoAgain(t *testing.T) {
	reads := 0
	m := searchWithInfo(&reads)
	m = runAll(m, m.fetchSelectedSearchInfo())
	if reads != 1 || m.searchInfo == nil {
		t.Fatalf("reads = %d, info = %v", reads, m.searchInfo)
	}
	m = runAll(m, m.remarkSearch())
	if reads != 2 || m.searchInfo == nil {
		t.Fatalf("after a write: reads = %d, info = %v, want it read again", reads, m.searchInfo)
	}
	m.activePanel = PanelFormulae
	m = runAll(m, m.remarkSearch())
	if reads != 2 || m.hasSearchInfo() {
		t.Fatalf("away from Search: reads = %d, info = %v, want it dropped", reads, m.searchInfo)
	}
}

// An info read a write overlapped does not land: it is read again.
func TestSearchInfoReadDuringAWriteIsReadAgain(t *testing.T) {
	reads := 0
	m := searchWithInfo(&reads)
	old := drainCmds(m.fetchSelectedSearchInfo())
	m.writeEnded("upgrade:jq")
	m = runAll(m, m.remarkSearch())
	nm, again := m.Update(old[0])
	m = asModel(nm)
	if m.searchInfo != nil {
		t.Fatal("info read before the write landed")
	}
	m = runAll(m, again)
	if reads != 2 || m.searchInfo == nil {
		t.Fatalf("reads = %d, info = %v, want the second read's", reads, m.searchInfo)
	}
}

// The cursor has left the row the info is of: a write drops the info, and does
// not put another row's in its place.
func TestWriteDropsTheInfoOfARowTheCursorLeft(t *testing.T) {
	reads := 0
	m := searchWithInfo(&reads)
	m = runAll(m, m.fetchSelectedSearchInfo())
	m.searchResults = append(m.searchResults, brew.SearchResult{Name: "bar", IsFormula: true})
	m.panels[PanelSearch].items = append(m.panels[PanelSearch].items, "bar")
	m.panels[PanelSearch].selected = 1
	m = runAll(m, m.remarkSearch())
	if reads != 1 || m.hasSearchInfo() {
		t.Fatalf("reads = %d, info = %v, want it dropped", reads, m.searchInfo)
	}
}
