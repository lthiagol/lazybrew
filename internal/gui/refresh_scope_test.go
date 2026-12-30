package gui

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/config"
	"lazybrew/internal/gui/task"
)

// The brew commands the refresh tests count, as the readers run them.
const (
	installedKey = "info --json=v2 --installed"
	outdatedKey  = "outdated --json"
	tapsKey      = "tap"
	servicesKey  = "services info --all --json"
)

// brewReads counts the brew commands a test's runner ran, by their arguments.
type brewReads struct {
	mu    sync.Mutex
	calls map[string]int
}

func (r *brewReads) add(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.calls == nil {
		r.calls = map[string]int{}
	}
	r.calls[key]++
}

func (r *brewReads) count(key string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[key]
}

func (r *brewReads) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = map[string]int{}
}

// readsRunner answers the reads of the lists, doctor and config with one formula,
// jq, installed; extra answers the rest. Every call is counted in r.
func readsRunner(r *brewReads, extra map[string]string) *brewtest.MockRunner {
	outputs := map[string]string{
		installedKey:      `{"formulae":[{"name":"jq"}],"casks":[]}`,
		outdatedKey:       `{"formulae":[],"casks":[]}`,
		tapsKey:           "",
		servicesKey:       `[]`,
		"doctor":          "Your system is ready to brew.",
		"config":          "HOMEBREW_VERSION: 4.0.0",
		"trust --json=v1": `{}`,
	}
	for k, v := range extra {
		outputs[k] = v
	}
	return &brewtest.MockRunner{ExecuteFn: func(ctx context.Context, args ...string) ([]byte, error) {
		key := strings.Join(args, " ")
		r.add(key)
		return []byte(outputs[key]), nil
	}}
}

// warmModel is a model whose cache-backed panels are loaded, and whose brew
// caches hold each read: a refresh then has something to drop, and the reads
// it makes show.
func warmModel(t *testing.T, r *brewReads) *Model {
	t.Helper()
	m := New(brew.NewClient(readsRunner(r, nil)), testConfig())
	for _, id := range refreshablePanels {
		m.panels[id].loaded = true
	}
	nm, cmd := m.Update(RefreshMsg{})
	m = feedBack(asModel(nm), cmd)
	r.reset()
	return m
}

// TestTaskEndReadsOnlyWhatItChanges: each task that ends reads again the brew
// lists it can change, and no others. The Status read is in every refresh, so
// the counts are per list: one brew call each, however many panels want it.
func TestTaskEndReadsOnlyWhatItChanges(t *testing.T) {
	type reads struct{ installed, outdated, taps, services int }
	cases := []struct {
		id   string
		want reads
	}{
		{"brew-update", reads{installed: 1, outdated: 1, taps: 1}},
		{"pin:jq", reads{installed: 1, outdated: 1}},
		{"tap-user/repo", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"untap:user/repo", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"repair:user/repo", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"trust:user/repo", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"untrust:user/repo", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"service-start:redis", reads{services: 1}},
		{"services-cleanup", reads{services: 1}},
		{"upgrade:jq", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"upgrade-all", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"install:jq", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"uninstall:jq", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"reinstall:jq", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"zap:claude-code", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"batch-upgrade:1:jq", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"cleanup", reads{installed: 1, outdated: 1, services: 1}},
		{"autoremove", reads{installed: 1, outdated: 1, services: 1}},
		{"brewfile-install", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
		{"brewfile-cleanup", reads{installed: 1, outdated: 1, taps: 1, services: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			var r brewReads
			m := warmModel(t, &r)
			nm, cmd := m.Update(TaskCompletedMsg{ID: tc.id, Title: "Task"})
			feedBack(asModel(nm), cmd)

			got := reads{
				installed: r.count(installedKey),
				outdated:  r.count(outdatedKey),
				taps:      r.count(tapsKey),
				services:  r.count(servicesKey),
			}
			if got != tc.want {
				t.Errorf("reads after %s = %+v, want %+v", tc.id, got, tc.want)
			}
		})
	}
}

// TestTaskEndsWithoutARefresh: a fetch and a Brewfile dump, check or list read
// nothing, and end with their toast and no "Data refreshed".
func TestTaskEndsWithoutARefresh(t *testing.T) {
	for _, id := range []string{"fetch:jq", "brewfile-dump", "brewfile-check", "brewfile-list"} {
		t.Run(id, func(t *testing.T) {
			var r brewReads
			m := warmModel(t, &r)
			// The warm-up's own "Data refreshed" is not the task's toast.
			m.toasts = nil
			nm, cmd := m.Update(TaskCompletedMsg{ID: id, Title: "Task"})
			m = feedBack(asModel(nm), cmd)

			if n := len(r.calls); n != 0 {
				t.Errorf("brew ran %v after %s, want no read", r.calls, id)
			}
			for _, toast := range m.toasts {
				if toast.Message == "Data refreshed" {
					t.Errorf("%s toasted \"Data refreshed\"", id)
				}
			}
			if !lastToastIs(m, "Task completed") {
				t.Errorf("last toast = %q, want the task's completion", lastToastText(m))
			}
		})
	}
}

// TestUpgradeWithSearchRowsReadsTheInstalledListOnce: the Search marks are read
// from the refresh's own installed list, not from a re-mark started beside it.
func TestUpgradeWithSearchRowsReadsTheInstalledListOnce(t *testing.T) {
	var r brewReads
	m := New(brew.NewClient(readsRunner(&r, nil)), testConfig())
	m.activePanel = PanelSearch
	m.searchResults = []brew.SearchResult{{Name: "jq", IsFormula: true}}
	m.panels[PanelSearch].items = searchItems(m.searchResults)
	m.panels[PanelSearch].loaded = true

	nm, cmd := m.Update(TaskCompletedMsg{ID: "upgrade:jq", Title: "Upgrade jq"})
	m = feedBack(asModel(nm), cmd)

	if got := r.count(installedKey); got != 1 {
		t.Errorf("`brew %s` ran %d times for one upgrade, want 1", installedKey, got)
	}
	if !m.searchResults[0].Installed {
		t.Error("the search row was not marked installed after the upgrade")
	}
}

// TestWriteEndCountsTheSearchRemark: the re-mark counter goes up when the write
// ends, not when its refresh runs, so a search that lands first compares it.
func TestWriteEndCountsTheSearchRemark(t *testing.T) {
	var r brewReads
	m := New(brew.NewClient(readsRunner(&r, nil)), testConfig())
	before := m.remarkGen

	nm, _ := m.Update(TaskCompletedMsg{ID: "upgrade:jq", Title: "Upgrade jq"})
	if got := asModel(nm).remarkGen; got != before+1 {
		t.Errorf("remarkGen after the write ended = %d, want %d", got, before+1)
	}
}

// TestUsedByTabFillsAfterARefreshThatLeavesItsPanelOut: the Used By tab of the
// visible Formulae panel reads again after a service write, which leaves that
// panel out of the refresh.
func TestUsedByTabFillsAfterARefreshThatLeavesItsPanelOut(t *testing.T) {
	var r brewReads
	m := New(brew.NewClient(readsRunner(&r, map[string]string{"uses --installed jq": "ffmpeg\n"})), testConfig())
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"jq"},
		Formulae: []brew.Formula{{Name: "jq"}}}))
	m.activePanel = PanelFormulae
	m.tabs = panelTabs[PanelFormulae]
	m.activeTab = formulaUsesTab
	key := tabKey(PanelFormulae, formulaUsesTab, "jq")

	m = feedBack(m, m.loadTabContent())
	if !strings.Contains(m.tabContent[key], "ffmpeg") {
		t.Fatalf("the Used By tab did not fill before the write: %q", m.tabContent[key])
	}

	nm, cmd := m.Update(TaskCompletedMsg{ID: "service-start:redis", Title: "start redis"})
	m = feedBack(asModel(nm), cmd)
	if !strings.Contains(m.tabContent[key], "ffmpeg") {
		t.Errorf("the Used By tab did not fill after the refresh: %q", m.tabContent[key])
	}
}

// countDoctorRuns counts the brew doctor runs r makes.
func countDoctorRuns(r *brewtest.MockRunner, runs *int32) *brewtest.MockRunner {
	base := r.ExecuteFn
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) == 1 && args[0] == "doctor" {
			atomic.AddInt32(runs, 1)
		}
		return base(ctx, args...)
	}
	return r
}

// TestLaunchRunsBrewDoctorOnce: one brew doctor run per launch, whatever
// update_on_start says, and whether the launch update fails or is refused.
func TestLaunchRunsBrewDoctorOnce(t *testing.T) {
	cases := []struct {
		name    string
		mode    config.UpdateMode
		fresh   bool
		failing bool
		refused bool
	}{
		{name: "never", mode: config.UpdateNever},
		{name: "auto fresh", mode: config.UpdateAuto, fresh: true},
		{name: "auto stale", mode: config.UpdateAuto},
		{name: "always", mode: config.UpdateAlways, fresh: true},
		{name: "always, update fails", mode: config.UpdateAlways, fresh: true, failing: true},
		{name: "auto stale, update fails", mode: config.UpdateAuto, failing: true},
		{name: "always, update refused", mode: config.UpdateAlways, fresh: true, refused: true},
		{name: "auto stale, update refused", mode: config.UpdateAuto, refused: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var updates, outdated, doctors int32
			at := time.Time{}
			if tc.fresh {
				at = time.Now().Add(-time.Hour)
			}
			repo := brewRepoWithFetchHead(t, at)
			var runner *brewtest.MockRunner
			if tc.failing {
				runner = failingUpdateRunner(repo, &updates, &outdated)
			} else {
				runner = launchRunner(repo, &updates, &outdated)
			}
			cfg := testConfig()
			cfg.Brew.UpdateOnStart = tc.mode
			m := New(brew.NewClient(countDoctorRuns(runner, &doctors)), cfg)
			if tc.refused {
				m.tasks = task.NewManager(1)
				// A parked task fills the queue, so the update's enqueue is refused.
				if _, err := m.tasks.Enqueue(&task.Task{ID: "parked"}); err != nil {
					t.Fatal(err)
				}
			}

			m = launchOf(m)

			if n := atomic.LoadInt32(&doctors); n != 1 {
				t.Errorf("brew doctor ran %d times at launch, want 1", n)
			}
		})
	}
}

// TestAlwaysLaunchDoctorWaitsForTheUpdate: under update_on_start: always the
// doctor run is the update's: none starts while the update runs.
func TestAlwaysLaunchDoctorWaitsForTheUpdate(t *testing.T) {
	var updates, outdated, doctors int32
	cfg := testConfig()
	cfg.Brew.UpdateOnStart = config.UpdateAlways
	m := New(brew.NewClient(countDoctorRuns(launchRunner(brewRepoWithFetchHead(t, time.Time{}), &updates, &outdated), &doctors)), cfg)

	nm, cmd := m.Update(StartUpdateMsg{})
	if n := atomic.LoadInt32(&doctors); n != 0 {
		t.Fatalf("brew doctor ran %d times before the update ended, want 0", n)
	}
	feedBack(asModel(nm), cmd)
	if n := atomic.LoadInt32(&doctors); n != 1 {
		t.Errorf("brew doctor ran %d times for the update, want 1", n)
	}
}

// TestAutoStaleLaunchDoctorWaitsForTheUpdate: a stale brew under auto runs the
// update, and the doctor run is the update's: none starts while it runs. The
// count is of starts (doctorGen), since a second run served from the diagnostics
// cache would not show in the runner's count.
func TestAutoStaleLaunchDoctorWaitsForTheUpdate(t *testing.T) {
	var updates, outdated, doctors int32
	repo := brewRepoWithFetchHead(t, time.Time{})
	m := New(brew.NewClient(countDoctorRuns(launchRunner(repo, &updates, &outdated), &doctors)), autoConfig())

	nm, cmd := m.Update(lastUpdateMsg{})
	if got := asModel(nm).doctorGen; got != 0 {
		t.Fatalf("brew doctor started %d times before the update ended, want 0", got)
	}
	m = feedBack(asModel(nm), cmd)
	if m.doctorGen != 1 {
		t.Errorf("brew doctor started %d times for the stale update, want 1", m.doctorGen)
	}
}

// TestLaunchDoctorRunsForAUserWhoMovedOn: the check of auto mode can answer after
// the user has left the Status panel. The Health card still waits for the run.
func TestLaunchDoctorRunsForAUserWhoMovedOn(t *testing.T) {
	m := New(brew.NewClient(brewtest.NewMockRunner()), autoConfig())
	m.switchPanel(PanelTaps)
	m = updateModel(m, lastUpdateMsg{at: time.Now()})
	if m.doctorGen != 1 {
		t.Errorf("brew doctor started %d times, want 1", m.doctorGen)
	}
}

// TestLaunchDoctorLeavesARunThatStarted: d pressed before the check answers has
// started the run, so a fresh brew starts no second one.
func TestLaunchDoctorLeavesARunThatStarted(t *testing.T) {
	m := New(brew.NewClient(brewtest.NewMockRunner()), autoConfig())
	nm, _ := m.openDoctorTab()
	m = updateModel(asModel(nm), lastUpdateMsg{at: time.Now()})
	if m.doctorGen != 1 {
		t.Errorf("brew doctor started %d times, want 1", m.doctorGen)
	}
}
