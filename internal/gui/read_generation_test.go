package gui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/gui/modal"
)

// landAll runs cmd, feeds each message it yields back through Update, and runs
// the commands those produce, until none is left. The reads run one at a time.
func landAll(t *testing.T, m *Model, cmd tea.Cmd) *Model {
	t.Helper()
	pending := drainCmds(cmd)
	for i := 0; len(pending) > 0; i++ {
		if i > 500 {
			t.Fatal("the reads did not settle")
		}
		msg := pending[0]
		pending = pending[1:]
		// A toast's tick re-arms itself while the toast lives: it is not a read.
		if _, ok := msg.(modal.ToastTickMsg); ok {
			continue
		}
		var next tea.Cmd
		m, next = preloadStep(m, msg)
		pending = append(pending, drainCmds(next)...)
	}
	return m
}

// servicesStateRunner answers `services list` with the JSON in *list, read when the
// read runs, and fails it while *fail is set.
func servicesStateRunner(list *string, fail *bool) *brewtest.MockRunner {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(_ context.Context, args ...string) ([]byte, error) {
		// The list is built from `services info`; a failed info read sends it to `services list`.
		if len(args) >= 2 && args[0] == "services" && args[1] == "info" {
			return nil, errors.New("brew services info: boom")
		}
		if len(args) >= 2 && args[0] == "services" && args[1] == "list" {
			if *fail {
				return nil, errors.New("brew services list: boom")
			}
			return []byte(*list), nil
		}
		return []byte("[]"), nil
	}
	return r
}

// TestOverlappingServicesReadsLandTheNewerList covers two Services reads in
// flight: the older one's landing changes nothing, and the spinner ends only
// with the newer one's landing, whichever lands first.
func TestOverlappingServicesReadsLandTheNewerList(t *testing.T) {
	for _, newerFirst := range []bool{false, true} {
		name := "older lands first"
		if newerFirst {
			name = "newer lands first"
		}
		t.Run(name, func(t *testing.T) {
			list := `[{"name":"old-svc","status":"none"}]`
			fail := false
			m := New(brew.NewClient(servicesStateRunner(&list, &fail)), testConfig())
			m, older := preloadStep(m, servicesReloadMsg{})
			m, newer := preloadStep(m, servicesReloadMsg{})
			olderMsgs := drainCmds(older)
			list = `[{"name":"new-svc","status":"none"}]`
			m.invalidatePanelCache(PanelServices)
			newerMsgs := drainCmds(newer)

			first, second := olderMsgs[0], newerMsgs[0]
			if newerFirst {
				first, second = second, first
			}
			m, _ = preloadStep(m, first)
			p := m.panels[PanelServices]
			if newerFirst {
				if p.loading || !slices.Equal(p.items, []string{"new-svc"}) {
					t.Fatalf("after the newer landing: loading=%v items=%v, want the spinner off and new-svc", p.loading, p.items)
				}
			} else {
				if !p.loading || p.items != nil {
					t.Fatalf("after the stale older landing: loading=%v items=%v, want the spinner on and no items", p.loading, p.items)
				}
			}

			m, _ = preloadStep(m, second)
			p = m.panels[PanelServices]
			if p.loading || !p.loaded || p.err != nil || !slices.Equal(p.items, []string{"new-svc"}) {
				t.Fatalf("final: loading=%v loaded=%v err=%v items=%v, want the newer list", p.loading, p.loaded, p.err, p.items)
			}
		})
	}
}

// TestStaleLandingChangesNothingOnItsPanel covers a failed read that a newer
// read has superseded: its error, its items and its tab content stay as they
// were, and its toast is not shown.
func TestStaleLandingChangesNothingOnItsPanel(t *testing.T) {
	list := `[{"name":"new-svc","status":"none"}]`
	fail := true
	m := New(brew.NewClient(servicesStateRunner(&list, &fail)), testConfig())
	p := m.panels[PanelServices]
	p.items = []string{"keep"}
	p.loaded = true
	keyed := tabKey(PanelServices, 0, "keep")
	m.tabContent[keyed] = "kept"

	m, older := preloadStep(m, servicesReloadMsg{})
	m, newer := preloadStep(m, servicesReloadMsg{})
	failed := drainCmds(older)
	fail = false
	m.invalidatePanelCache(PanelServices)

	m, _ = preloadStep(m, failed[0])
	p = m.panels[PanelServices]
	if p.err != nil || !slices.Equal(p.items, []string{"keep"}) || !p.loading || !p.loaded {
		t.Fatalf("after the stale failure: err=%v items=%v loading=%v loaded=%v, want err nil, items kept, still loading", p.err, p.items, p.loading, p.loaded)
	}
	if m.tabContent[keyed] != "kept" {
		t.Fatalf("the stale landing cleared the tab content: %q", m.tabContent[keyed])
	}
	if got := lastToastText(m); got != "" {
		t.Fatalf("the stale landing showed toast %q", got)
	}

	m, _ = preloadStep(m, drainCmds(newer)[0])
	p = m.panels[PanelServices]
	if p.loading || p.err != nil || !slices.Equal(p.items, []string{"new-svc"}) {
		t.Fatalf("after the newer landing: loading=%v err=%v items=%v", p.loading, p.err, p.items)
	}
	if _, ok := m.tabContent[keyed]; ok {
		t.Fatal("the landing that applied should clear the panel's tab content")
	}
}

// TestOverlappingRefreshesToastOnce covers two refreshes in flight: their reads
// land in either order and "Data refreshed" comes once, when the last read lands.
func TestOverlappingRefreshesToastOnce(t *testing.T) {
	var calls []string
	m := preloadModel(t, testConfig(), &calls, "")
	m, first := preloadStep(m, RefreshMsg{})
	m, second := preloadStep(m, RefreshMsg{})
	reads := append(drainCmds(second), drainCmds(first)...)
	for _, msg := range reads {
		m, _ = preloadStep(m, msg)
	}

	if m.refreshing != 0 {
		t.Fatalf("refreshing = %d after every read landed, want 0", m.refreshing)
	}
	toasts := 0
	for _, toast := range m.toasts {
		if toast.Message == "Data refreshed" {
			toasts++
		}
	}
	if toasts != 1 {
		t.Fatalf("%d \"Data refreshed\" toasts, want 1", toasts)
	}
}

// TestStalePreloadReadStillStartsTheNextQueuedRead covers a preload read that a
// refresh has superseded: it changes nothing, but it frees its slot, and the next
// queued read starts.
func TestStalePreloadReadStillStartsTheNextQueuedRead(t *testing.T) {
	var calls []string
	m := preloadModel(t, preloadConfig(), &calls, "")
	m, cmd := preloadStep(m, statusLoaded())
	reads := drainCmds(cmd)
	if len(reads) != 2 {
		t.Fatalf("the preload started %d reads, want 2 (Formulae and Outdated)", len(reads))
	}

	m.activePanel = PanelFormulae
	m, _ = preloadStep(m, RefreshMsg{})
	m, next := preloadStep(m, reads[0])

	started := drainCmds(next)
	if len(started) != 1 {
		t.Fatalf("the stale landing started %d reads, want the next queued one", len(started))
	}
	if msg, ok := started[0].(preloadedMsg); !ok || msg.PanelID != PanelCasks {
		t.Fatalf("the next read = %#v, want the Casks preload read", started[0])
	}
	if m.preload.inFlight != 2 {
		t.Fatalf("inFlight = %d, want 2 (Outdated and Casks)", m.preload.inFlight)
	}
	if p := m.panels[PanelFormulae]; p.items != nil || !p.loading {
		t.Fatalf("the stale preload landing changed Formulae: items=%v loading=%v", p.items, p.loading)
	}
}

// queryRunner answers a search with its query as the one row. The query
// failQuery fails.
func queryRunner(failQuery string) *brewtest.MockRunner {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) >= 2 && args[0] == "search" && args[1] == "--formula" {
			query := args[len(args)-1]
			if query == failQuery {
				return nil, errors.New("brew search: boom")
			}
			return []byte(query + "\n"), nil
		}
		return []byte{}, nil
	}
	r.ExecuteJSONFn = func(_ context.Context, result any, _ ...string) error {
		return jsonInto(result, `{"formulae": [], "casks": []}`)
	}
	return r
}

// TestSearchesLandTheNewerRowsWhenTheOlderLandsLast covers two searches in
// flight, the older one landing last: it shows no rows and no error.
func TestSearchesLandTheNewerRowsWhenTheOlderLandsLast(t *testing.T) {
	for _, olderFails := range []bool{false, true} {
		name := "older succeeds"
		if olderFails {
			name = "older fails"
		}
		t.Run(name, func(t *testing.T) {
			failQuery := ""
			if olderFails {
				failQuery = "old-query"
			}
			m := New(brew.NewClient(queryRunner(failQuery)), testConfig())
			older := drainCmds(m.executeSearch("old-query"))
			newer := drainCmds(m.executeSearch("new-query"))

			m, _ = preloadStep(m, newer[0])
			m, _ = preloadStep(m, older[0])

			p := m.panels[PanelSearch]
			if p.loading || p.err != nil || !slices.Equal(p.items, []string{"new-query"}) {
				t.Fatalf("loading=%v err=%v items=%v, want the newer search's row", p.loading, p.err, p.items)
			}
			if got := lastToastText(m); got != "" {
				t.Fatalf("the older search showed toast %q", got)
			}
		})
	}
}

// TestTabReadSupersededByARefreshIsDroppedAndTheTabFills covers a tab read that a
// refresh supersedes: its landing leaves the map alone, and the tab still fills
// from the read the refresh's landing starts.
func TestTabReadSupersededByARefreshIsDroppedAndTheTabFills(t *testing.T) {
	m := New(brew.NewClient(reversedFormulaeRunner(t)), testConfig())
	m = updateModel(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"bash"}, Formulae: []brew.Formula{{Name: "bash"}}})
	m.switchPanel(PanelFormulae)
	m.activeTab = formulaUsesTab
	key := tabKey(PanelFormulae, formulaUsesTab, "bash")

	tabRead := m.loadTabContent()
	if m.tabFetching[key] == 0 {
		t.Fatal("the Uses tab read is not in flight")
	}
	m, refresh := preloadStep(m, RefreshMsg{})
	if m.tabFetching[key] != 0 {
		t.Fatal("the refresh should have cleared the in-flight tab read")
	}

	m, _ = preloadStep(m, drainCmds(tabRead)[0])
	if _, ok := m.tabContent[key]; ok {
		t.Fatal("the superseded tab read filled the tab")
	}

	m = landAll(t, m, refresh)
	if _, ok := m.tabContent[key]; !ok {
		t.Fatal("the Uses tab did not fill from the read after the refresh")
	}
	if m.tabFetching[key] != 0 {
		t.Fatal("the Uses tab is still marked in flight after it filled")
	}
}

// reversedFormulaeRunner answers `info --json=v2 --installed` with brew's real
// fixture, its formulae in reverse order, so the panel's sort moves them.
func reversedFormulaeRunner(t *testing.T) *brewtest.MockRunner {
	t.Helper()
	raw, err := os.ReadFile("../brew/testdata/info_bash_fish.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Formulae []json.RawMessage `json:"formulae"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(doc.Formulae)
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	r := brewtest.NewMockRunner()
	r.ExecuteJSONFn = func(_ context.Context, result any, _ ...string) error {
		return jsonInto(result, string(out))
	}
	return r
}

// TestFormulaeLoadBesideMarkInstalledKeepsTheCachedList covers the Formulae read
// sorting the list the brew cache shares: the read sorts a copy, and a reader of
// the cached list (brew.MarkInstalled) runs beside it cleanly under -race.
func TestFormulaeLoadBesideMarkInstalledKeepsTheCachedList(t *testing.T) {
	client := brew.NewClient(reversedFormulaeRunner(t))
	list, err := client.Formulae.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "fish" {
		t.Fatalf("the cached list = %v, want fish then bash", list)
	}
	results := []brew.SearchResult{{Name: "bash", IsFormula: true}}

	done := make(chan struct{})
	go func() {
		defer close(done)
		brew.MarkInstalled(results, list, nil)
	}()
	msg := fetchPanelData(client, PanelFormulae)().(DataLoadedMsg)
	<-done

	if list[0].Name != "fish" {
		t.Fatalf("the Formulae read sorted the cached list in place: %s first", list[0].Name)
	}
	if !slices.Equal(msg.Items, []string{"bash", "fish"}) {
		t.Fatalf("the Formulae panel items = %v, want bash then fish", msg.Items)
	}
}

// TestRefreshReadsAFailedPanelAgainAndNoNeverOpenedOne covers R after a Services
// load failed: Services is read again, and a panel never opened is not read.
func TestRefreshReadsAFailedPanelAgainAndNoNeverOpenedOne(t *testing.T) {
	var calls []string
	// The list is built from `services info`, so both services reads fail.
	m := preloadModel(t, testConfig(), &calls, "services")
	m = landAll(t, m, m.switchPanel(PanelServices))
	if p := m.panels[PanelServices]; p.err == nil || !p.loaded {
		t.Fatalf("the Services load should have failed and landed: err=%v loaded=%v", p.err, p.loaded)
	}
	// R always reads the active panel: leave Services, so only its failure asks.
	m.activePanel = PanelStatus

	m, refresh := preloadStep(m, RefreshMsg{})
	if !m.panels[PanelServices].loading {
		t.Fatal("R did not read the failed Services panel again")
	}
	if m.panels[PanelOutdated].loading || m.panels[PanelTaps].loading {
		t.Fatal("R read a panel that was never opened")
	}
	reread := false
	for _, msg := range drainCmds(refresh) {
		switch msg := msg.(type) {
		case DataLoadedMsg:
			if msg.PanelID == PanelServices {
				reread = true
			}
			if msg.PanelID == PanelOutdated || msg.PanelID == PanelTaps {
				t.Fatalf("R landed a read of the never-opened %s panel", msg.PanelID)
			}
		}
	}
	if !reread {
		t.Fatal("the refresh issued no Services read")
	}
}

// A refresh while a panel's first read runs reads it again, and the first read's
// rows, which may be older than the write behind the refresh, do not land. A
// panel only queued for the preload is not read by the refresh.
func TestRefreshReplacesAFirstReadStillRunning(t *testing.T) {
	m := newTestModel()
	m.issueRead(PanelOutdated, func() tea.Msg { return nil })
	first := m.panels[PanelOutdated].readGen
	m.panels[PanelTaps].loading = true
	m.preload.queue = []PanelID{PanelTaps}

	m = updateModel(m, RefreshMsg{})
	if got := m.panels[PanelTaps].readGen; got != 0 {
		t.Fatalf("the refresh read a queued panel (gen %d)", got)
	}
	old := DataLoadedMsg{PanelID: PanelOutdated, Items: []string{"jq"}, Formulae: []brew.Formula{{Name: "jq"}}}
	old.gen = first
	m = updateModel(m, old)
	if p := m.panels[PanelOutdated]; p.loaded || !p.loading {
		t.Fatal("rows read before the refresh landed as current")
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Items: []string{}}).(DataLoadedMsg))
	if p := m.panels[PanelOutdated]; !p.loaded || p.loading || len(p.items) != 0 {
		t.Fatalf("the refresh's read should land, got loaded=%v items=%v", p.loaded, p.items)
	}
}

// R on a panel that waits in the preload queue is that panel's read: it leaves
// the queue, so a later refresh knows its first read is running.
func TestReadOfAQueuedPanelLeavesTheQueue(t *testing.T) {
	m := newTestModel()
	m.panels[PanelTaps].loading = true
	m.preload.queue = []PanelID{PanelTaps, PanelServices}
	m.activePanel = PanelTaps
	m = updateModel(m, RefreshMsg{})
	first := m.panels[PanelTaps].readGen
	if slices.Contains(m.preload.queue, PanelTaps) || !slices.Contains(m.preload.queue, PanelServices) {
		t.Fatalf("queue = %v, want only Services", m.preload.queue)
	}
	m.activePanel = PanelStatus
	m = updateModel(m, RefreshMsg{})
	if got := m.panels[PanelTaps].readGen; got != first+1 {
		t.Fatalf("the second refresh did not read Taps again: gen %d, want %d", got, first+1)
	}
}

// A write that ends while a search runs makes the search's marks old: they are
// read again when it lands. A search no write overlapped is not marked twice.
func TestSearchLandingAfterAWriteReadsItsMarksAgain(t *testing.T) {
	for _, write := range []bool{true, false} {
		m := New(brew.NewClient(queryRunner("")), testConfig())
		search := drainCmds(m.executeSearch("jq"))
		if write {
			m.writeEnded("upgrade:jq")
		}
		done := search[0].(SearchDoneMsg)
		done.Raw[0].Installed = true // read before the uninstall
		m, cmd := preloadStep(m, done)
		for _, msg := range drainCmds(cmd) {
			m, _ = preloadStep(m, msg)
		}
		if got := m.searchResults[0].Installed; got == write {
			t.Errorf("write=%v: installed=%v", write, got)
		}
	}
}

// A stale landing leaves the dashboard counts alone, and a stale Status landing
// does not start the preload.
func TestStaleLandingLeavesCountsAndPreloadAlone(t *testing.T) {
	var calls []string
	m := preloadModel(t, preloadConfig(), &calls, "")
	nop := func() tea.Msg { return nil }
	m.issueRead(PanelStatus, nop)
	m, _ = preloadStep(m, statusLoaded())
	if m.preload.started {
		t.Fatal("a stale Status landing started the preload")
	}
	m.issueRead(PanelTaps, nop)
	m, _ = preloadStep(m, DataLoadedMsg{PanelID: PanelTaps, Taps: []brew.Tap{{Name: "a/b"}}})
	if m.landed.Taps.Known || m.status.Taps.Known {
		t.Fatal("a stale Taps landing set the dashboard's count")
	}
}
