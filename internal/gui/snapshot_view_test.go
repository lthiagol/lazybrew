package gui

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/config"
	"lazybrew/internal/snapshot"
)

// fakeSnapshot is a Snapshotter that keeps what it is asked to save. A gate, when
// set, holds a Save until the test releases it.
type fakeSnapshot struct {
	mu    sync.Mutex
	data  snapshot.Data
	loads int
	saves []snapshot.Data
	err   error
	gate  chan struct{}
}

func (f *fakeSnapshot) Load() snapshot.Data {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loads++
	return f.data
}

func (f *fakeSnapshot) Save(d snapshot.Data) error {
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saves = append(f.saves, d)
	return f.err
}

func (f *fakeSnapshot) savedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.saves)
}

// savedAge is how long ago the fixture's parts were read: two hours.
const savedAge = 2 * time.Hour

// savedFixture is a snapshot of every part a launch shows, read savedAge ago.
func savedFixture() snapshot.Data {
	at := time.Now().Add(-savedAge)
	return snapshot.Data{
		Formulae: snapshot.Part[[]brew.Formula]{At: at, Value: []brew.Formula{
			{Name: "jq", Version: "1.7"},
			{Name: "wget", Version: "1.24"},
		}},
		Casks: snapshot.Part[[]brew.Cask]{At: at, Value: []brew.Cask{{Name: "iterm2", Version: "3.5"}}},
		Outdated: snapshot.Part[snapshot.Outdated]{At: at, Value: snapshot.Outdated{
			Formulae: []brew.Formula{{Name: "wget", Version: "1.24", NewVersion: "1.25"}},
		}},
		Taps: snapshot.Part[snapshot.Taps]{At: at, Value: snapshot.Taps{
			Taps:    []brew.Tap{{Name: "homebrew/core", IsOfficial: true}, {Name: "acme/tools"}},
			Trusted: []brew.TrustEntry{{Name: "acme/tools/x", Type: brew.TrustTypeFormula, Tap: "acme/tools"}},
		}},
	}
}

// seededModel is the model a launch with snap builds, sized to a terminal.
func seededModel(t *testing.T, snap Snapshotter, cfg *config.Config, w, h int) *Model {
	t.Helper()
	m := New(brew.NewClient(brewtest.NewMockRunner()), cfg)
	m.UseSnapshot(snap)
	return updateModel(m, tea.WindowSizeMsg{Width: w, Height: h})
}

// frameRow is the first row of frame that holds every substring, "" if none does.
func frameRow(frame string, subs ...string) string {
	for _, row := range strings.Split(frame, "\n") {
		ok := true
		for _, s := range subs {
			if !strings.Contains(row, s) {
				ok = false
				break
			}
		}
		if ok {
			return row
		}
	}
	return ""
}

// currentLanding is msg as the read that is the panel's latest sends it.
func currentLanding(m *Model, msg DataLoadedMsg) DataLoadedMsg {
	msg.gen = m.panels[msg.PanelID].readGen
	return msg
}

// landAndSave lands msg the way landData does, then runs the save it starts and
// feeds its end back, as the program does.
func landAndSave(m *Model, msg DataLoadedMsg) *Model {
	for _, got := range drainCmds(m.landData(msg, false)) {
		if _, ok := got.(snapshotSavedMsg); ok {
			m = updateModel(m, got)
		}
	}
	return m
}

// mainUpdating is whether the main area, not a sidebar box, says it is updating.
func mainUpdating(m *Model) bool {
	return strings.Contains(ansi.Strip(m.renderMainPanelIn(m.screenLayout())), "Updating ∙")
}

func TestSavedRowsShowWithTheirAgeOnTheFirstFrame(t *testing.T) {
	fake := &fakeSnapshot{data: savedFixture()}
	m := seededModel(t, fake, testConfig(), 120, 40)
	frame := plainView(m)
	if frameRow(frame, "Formulae", "2h ago") == "" {
		t.Errorf("the Formulae box does not show its age on the first frame:\n%s", frame)
	}
	if frameRow(frame, "jq") == "" || frameRow(frame, "wget") == "" {
		t.Errorf("the saved Formulae rows are not drawn:\n%s", frame)
	}
	if frameRow(frame, "Taps", "2h ago") == "" {
		t.Errorf("the Taps box does not show its age:\n%s", frame)
	}
	if fake.loads != 1 {
		t.Errorf("UseSnapshot loaded %d times, want once", fake.loads)
	}
}

func TestNoSnapshotShowsNotLoadedAsBefore(t *testing.T) {
	m := New(brew.NewClient(brewtest.NewMockRunner()), testConfig())
	frame := plainView(updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	if frameRow(frame, "Formulae", "not loaded") == "" {
		t.Errorf("without a snapshot the Formulae box should say not loaded:\n%s", frame)
	}
}

func TestSavedEmptyListShowsItsAgeAndIsReadWhenOpened(t *testing.T) {
	// gob keeps no empty list: a saved empty part loads with nil rows.
	d := savedFixture()
	d.Formulae.Value = nil
	m := seededModel(t, &fakeSnapshot{data: d}, testConfig(), 120, 40)
	frame := plainView(m)
	if frameRow(frame, "Formulae", "2h ago") == "" {
		t.Errorf("an empty saved list should show its age:\n%s", frame)
	}
	if frameRow(frame, "Formulae", "not loaded") != "" {
		t.Errorf("an empty saved list reads as not loaded:\n%s", frame)
	}
	m, cmd := stepMsg(m, tea.KeyPressMsg{Code: '2', Text: "2"})
	if cmd == nil || !m.panels[PanelFormulae].loading {
		t.Errorf("opening a saved empty list should read it: loading=%v cmd=%v", m.panels[PanelFormulae].loading, cmd != nil)
	}
}

func TestOpeningASavedPanelReadsIt(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m, cmd := stepMsg(m, tea.KeyPressMsg{Code: '2', Text: "2"})
	if cmd == nil || !m.panels[PanelFormulae].loading {
		t.Fatalf("opening a saved panel should read it: loading=%v cmd=%v", m.panels[PanelFormulae].loading, cmd != nil)
	}
	frame := plainView(m)
	if !mainUpdating(m) {
		t.Errorf("the saved panel should say it is updating:\n%s", frame)
	}
	if !m.spinning() {
		t.Error("a saved panel whose read runs should keep the spinner going")
	}
}

func TestSeededScreenWithNothingLoadingDoesNotSpin(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m = updateModel(m, statusLoaded())
	m.doctorPending = false
	if m.spinning() {
		t.Error("saved rows with nothing loading must not keep the spinner ticking")
	}
}

func TestLiveLandingReplacesSavedRowsAndKeepsTheCursorByName(t *testing.T) {
	fake := &fakeSnapshot{data: savedFixture()}
	m := seededModel(t, fake, testConfig(), 120, 40)
	m = sendKey(m, "2")
	p := m.panels[PanelFormulae]
	p.selectRow("wget", rowKind{})
	landing := currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae,
		Items:    []string{"curl", "jq", "wget"},
		Formulae: []brew.Formula{{Name: "curl"}, {Name: "jq"}, {Name: "wget"}},
	})
	m = updateModel(m, landing)
	p = m.panels[PanelFormulae]
	if p.saved() || !p.loaded || p.loading {
		t.Errorf("after the live landing: saved=%v loaded=%v loading=%v, want false true false", p.saved(), p.loaded, p.loading)
	}
	if got := p.selectedName(); got != "wget" {
		t.Errorf("cursor on %q, want it kept on wget", got)
	}
	frame := plainView(m)
	if frameRow(frame, "2 ∘ Formulae", "2h ago") != "" {
		t.Errorf("the saved age is still on the Formulae box:\n%s", frame)
	}
	if frameRow(frame, "Formulae", "3") == "" {
		t.Errorf("the Formulae box should count the three live rows:\n%s", frame)
	}
}

func TestFailedReadKeepsSavedRowsSaysWhyAndReadsAgainOnOpen(t *testing.T) {
	// Wide enough for the whole line: a narrower main area cuts its end.
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 200, 40)
	m = sendKey(m, "2")
	m = updateModel(m, currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae, Err: errors.New("brew list: boom")}))
	p := m.panels[PanelFormulae]
	if !p.saved() || p.err == nil || len(p.items) != 2 {
		t.Fatalf("a failed read should keep the saved rows and their age: saved=%v err=%v items=%v", p.saved(), p.err, p.items)
	}
	frame := plainView(m)
	want := "Update failed, R to retry. Showing data from 2h ago. brew list: boom"
	if !strings.Contains(frame, want) {
		t.Errorf("the failure line is missing, want %q:\n%s", want, frame)
	}
	if frameRow(frame, "jq") == "" {
		t.Errorf("the saved rows should still be drawn after a failure:\n%s", frame)
	}
	m = sendKey(m, "3")
	m, cmd := stepMsg(m, tea.KeyPressMsg{Code: '2', Text: "2"})
	if cmd == nil || !m.panels[PanelFormulae].loading {
		t.Errorf("opening the panel again should read again: loading=%v", m.panels[PanelFormulae].loading)
	}
}

func TestFailureLineFitsAnEightyColumnTerminal(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 80, 24)
	m = sendKey(m, "2")
	long := strings.Repeat("a long reason ", 12)
	m = updateModel(m, currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae, Err: errors.New(long)}))
	frame := plainView(m)
	row := frameRow(frame, "Update failed, R to retry. Showing")
	if row == "" {
		t.Fatalf("the failure line is missing:\n%s", frame)
	}
	for _, r := range strings.Split(frame, "\n") {
		if w := ansi.StringWidth(r); w > 80 {
			t.Fatalf("a row is %d cells wide on an 80 column terminal: %q", w, r)
		}
	}
}

func TestDashboardShowsSavedCountsUntilStatusLands(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	frame := plainView(m)
	if !mainUpdating(m) {
		t.Errorf("the dashboard should say what it shows:\n%s", frame)
	}
	if frameRow(frame, "Formulae", "2 installed") == "" || frameRow(frame, "Casks", "1 installed") == "" {
		t.Errorf("the dashboard should show the saved counts:\n%s", frame)
	}
	if frameRow(frame, "Version:", "…") == "" || strings.Contains(frame, "unknown") {
		t.Errorf("brew's version should read as pending:\n%s", frame)
	}
	if frameRow(frame, "Services", "…") == "" {
		t.Errorf("Services should read as pending while the saved counts show:\n%s", frame)
	}
	st := statusSummary{Formulae: knownCount{N: 5, Known: true}}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, Summary: st, Items: statusRows(st)}))
	frame = plainView(m)
	if mainUpdating(m) || strings.Contains(frame, "Showing data from") {
		t.Errorf("the live dashboard still says it shows saved data:\n%s", frame)
	}
	if frameRow(frame, "Formulae", "5 installed") == "" {
		t.Errorf("the live count should replace the saved one:\n%s", frame)
	}
}

func TestDashboardKeepsSavedCountsWhenFormulaeFails(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m = sendKey(m, "2")
	m = updateModel(m, currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae, Err: errors.New("boom")}))
	m = sendKey(m, "1")
	frame := plainView(m)
	if frameRow(frame, "Formulae", "2 installed") == "" {
		t.Errorf("a failed formulae read should keep the saved dashboard count:\n%s", frame)
	}
	if !mainUpdating(m) {
		t.Errorf("the dashboard should still say what it shows:\n%s", frame)
	}
}

func TestPreloadOnReadsTheSavedPanels(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, preloadConfig(), 120, 40)
	m, _ = preloadStep(m, statusLoaded())
	for _, id := range []PanelID{PanelFormulae, PanelCasks, PanelOutdated, PanelTaps} {
		if !m.panels[id].loading {
			t.Errorf("preload on: %v is not read after the Status landing", id)
		}
	}
}

func TestPreloadOffLeavesTheSavedPanelsUntilOpened(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m, _ = preloadStep(m, statusLoaded())
	for _, id := range []PanelID{PanelFormulae, PanelCasks, PanelOutdated, PanelTaps} {
		if m.panels[id].loading {
			t.Errorf("preload off: %v is read before it is opened", id)
		}
	}
}

// TestWhatIsSavedAndWhatIsNot is the table of which landings the snapshot keeps.
// A kept landing puts its new rows in the saved part; a dropped one saves nothing.
func TestWhatIsSavedAndWhatIsNot(t *testing.T) {
	cases := []struct {
		name  string
		msg   DataLoadedMsg
		stale bool
		saved bool
		// changed is whether the saved data holds the landed rows.
		changed func(d snapshot.Data) bool
	}{
		{name: "formulae", saved: true,
			msg:     DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"curl"}, Formulae: []brew.Formula{{Name: "curl"}}},
			changed: func(d snapshot.Data) bool { return len(d.Formulae.Value) == 1 && d.Formulae.Value[0].Name == "curl" }},
		{name: "casks", saved: true,
			msg:     DataLoadedMsg{PanelID: PanelCasks, Items: []string{"zed"}, Casks: []brew.Cask{{Name: "zed"}}},
			changed: func(d snapshot.Data) bool { return len(d.Casks.Value) == 1 && d.Casks.Value[0].Name == "zed" }},
		{name: "outdated", saved: true,
			msg: DataLoadedMsg{PanelID: PanelOutdated, Items: []string{"curl"}, Formulae: []brew.Formula{{Name: "curl"}}},
			changed: func(d snapshot.Data) bool {
				return len(d.Outdated.Value.Formulae) == 1 && d.Outdated.Value.Formulae[0].Name == "curl"
			}},
		{name: "taps", saved: true,
			msg: DataLoadedMsg{PanelID: PanelTaps, Taps: []brew.Tap{{Name: "new/tap"}}},
			changed: func(d snapshot.Data) bool {
				return len(d.Taps.Value.Taps) == 1 && d.Taps.Value.Taps[0].Name == "new/tap"
			}},
		{name: "taps with trust unknown",
			msg: DataLoadedMsg{PanelID: PanelTaps, Taps: []brew.Tap{{Name: "new/tap"}}, TrustUnknown: true}},
		{name: "taps with a trust error",
			msg: DataLoadedMsg{PanelID: PanelTaps, Taps: []brew.Tap{{Name: "new/tap"}}, TrustErr: errors.New("trust")}},
		{name: "failed formulae",
			msg: DataLoadedMsg{PanelID: PanelFormulae, Err: errors.New("boom")}},
		{name: "stale formulae", stale: true,
			msg: DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"curl"}, Formulae: []brew.Formula{{Name: "curl"}}}},
		{name: "services",
			msg: DataLoadedMsg{PanelID: PanelServices, Items: []string{"redis"}, Services: []brew.Service{{Name: "redis"}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := &fakeSnapshot{data: savedFixture()}
			m := seededModel(t, fake, testConfig(), 120, 40)
			msg := c.msg
			if c.stale {
				msg.gen = m.panels[msg.PanelID].readGen + 1
			} else {
				msg = currentLanding(m, msg)
			}
			m = landAndSave(m, msg)
			if got := fake.savedCount() == 1; got != c.saved {
				t.Fatalf("saved = %v (saves %d), want %v", got, fake.savedCount(), c.saved)
			}
			if c.saved && !c.changed(fake.saves[0]) {
				t.Fatalf("the save does not hold the landed rows: %+v", fake.saves[0])
			}
		})
	}
}

// TestFailedReadKeepsTheSavedPartAndItsTime checks the part a failed landing
// leaves in the snapshot: the old value and the old time.
func TestFailedReadKeepsTheSavedPartAndItsTime(t *testing.T) {
	fake := &fakeSnapshot{data: savedFixture()}
	m := seededModel(t, fake, testConfig(), 120, 40)
	m = landAndSave(m, currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae, Err: errors.New("boom")}))
	if fake.savedCount() != 0 {
		t.Fatalf("a failed read saved %d times", fake.savedCount())
	}
	if got := m.snapData.Formulae; !got.At.Equal(fake.data.Formulae.At) || len(got.Value) != 2 {
		t.Fatalf("the failed read changed the part: %+v", got)
	}
}

func TestSavedFullListNotTheFilterRows(t *testing.T) {
	fake := &fakeSnapshot{data: savedFixture()}
	m := seededModel(t, fake, testConfig(), 120, 40)
	m = sendKey(m, "2")
	p := m.panels[PanelFormulae]
	// The `/` filter on saved rows: the query narrows what the list shows.
	p.unfilteredItems, p.unfilteredFormulae = p.items, p.formulae
	p.query = "j"
	p.narrow("", rowKind{})
	landing := currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae,
		Items:    []string{"curl", "jq", "wget"},
		Formulae: []brew.Formula{{Name: "curl"}, {Name: "jq"}, {Name: "wget"}},
	})
	m = landAndSave(m, landing)
	p = m.panels[PanelFormulae]
	if p.query != "j" || len(p.items) != 1 || p.items[0] != "jq" {
		t.Fatalf("the filter did not survive the landing: query=%q items=%v", p.query, p.items)
	}
	if fake.savedCount() != 1 || len(fake.saves[0].Formulae.Value) != 3 {
		t.Fatalf("the save should hold the full list of three, saves=%d", fake.savedCount())
	}
}

func TestOneSaveAtATimeTheLastDataWins(t *testing.T) {
	fake := &fakeSnapshot{data: savedFixture()}
	m := seededModel(t, fake, testConfig(), 120, 40)
	first := drainCmds(m.landData(currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae,
		Items: []string{"aa"}, Formulae: []brew.Formula{{Name: "aa"}}}), false))
	second := drainCmds(m.landData(currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae,
		Items: []string{"bb"}, Formulae: []brew.Formula{{Name: "bb"}}}), false))
	if len(first) != 1 || len(second) != 0 {
		t.Fatalf("the first landing starts one save and the second none: got %d and %d messages", len(first), len(second))
	}
	// The first save ends; the one held meanwhile starts then, with the data it finds.
	_, cmd := stepMsg(m, first[0])
	if cmd == nil {
		t.Fatal("the save that was held should start when the running one ends")
	}
	drainCmds(cmd)
	if fake.savedCount() != 2 {
		t.Fatalf("saves = %d, want two", fake.savedCount())
	}
	if names := fake.saves[1].Formulae.Value; len(names) != 1 || names[0].Name != "bb" {
		t.Fatalf("the second save holds %v, want the last data bb", names)
	}
}

func TestSaveRunsWhileTheScreenKeepsLanding(t *testing.T) {
	fake := &fakeSnapshot{data: savedFixture(), gate: make(chan struct{})}
	m := seededModel(t, fake, testConfig(), 120, 40)
	save := m.landData(currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae,
		Items: []string{"aa"}, Formulae: []brew.Formula{{Name: "aa"}}}), false)
	// The save runs off the UI loop, as the program runs a command: it blocks in
	// Save until the gate opens.
	ended := make(chan []tea.Msg)
	go func() { ended <- drainCmds(save) }()
	// The UI loop lands again while the save is blocked: it changes its own copy,
	// and the save keeps the data it started with.
	m = landAndSave(m, currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae,
		Items: []string{"bb"}, Formulae: []brew.Formula{{Name: "bb"}}}))
	close(fake.gate)
	msgs := <-ended
	if fake.savedCount() != 1 || fake.saves[0].Formulae.Value[0].Name != "aa" {
		t.Fatalf("the running save must hold the data it started with: saves=%d", fake.savedCount())
	}
	// The landing that came meanwhile is saved when the running save ends.
	_, cmd := stepMsg(m, msgs[0])
	drainCmds(cmd)
	if fake.savedCount() != 2 || fake.saves[1].Formulae.Value[0].Name != "bb" {
		t.Fatalf("the held landing was not saved after the running one: saves=%d", fake.savedCount())
	}
}

func TestFailedSaveIsSilentAndTheNextSaveStillRuns(t *testing.T) {
	fake := &fakeSnapshot{data: savedFixture(), err: errors.New("disk full")}
	m := seededModel(t, fake, testConfig(), 120, 40)
	m = landAndSave(m, currentLanding(m, DataLoadedMsg{PanelID: PanelCasks, Items: []string{"zed"}, Casks: []brew.Cask{{Name: "zed"}}}))
	if m.snapSaving {
		t.Fatal("a failed save must end, so the next one can run")
	}
	if !m.panels[PanelCasks].loaded || m.panels[PanelCasks].err != nil {
		t.Fatal("a failed save changes nothing on the panel")
	}
}

// TestAgoTextIsDaysFromFortyEightHours pins the unit: hours up to 48, then days.
func TestAgoTextIsDaysFromFortyEightHours(t *testing.T) {
	cases := map[time.Duration]string{
		47*time.Hour + 59*time.Minute: "47h ago",
		48 * time.Hour:                "2d ago",
		72 * time.Hour:                "3d ago",
	}
	for d, want := range cases {
		if got := agoText(d); got != want {
			t.Errorf("agoText(%v) = %q, want %q", d, got, want)
		}
	}
}

// TestNoKeyActsOnSavedRows presses every key on every saved panel, loading, at
// rest and after a failed read: none opens a dialog, queues a task or selects a
// row for a batch. A key added later that writes must be held too (heldKeys).
func TestNoKeyActsOnSavedRows(t *testing.T) {
	states := map[string]func(p *panelData){
		"at rest": func(p *panelData) { p.loading = false },
		"loading": func(p *panelData) { p.loading = true },
		"failed":  func(p *panelData) { p.loading, p.loaded, p.err = false, true, errors.New("boom") },
	}
	keys := []tea.KeyPressMsg{{Code: tea.KeySpace, Text: " "}, {Code: tea.KeyEnter}}
	for c := '!'; c <= '~'; c++ {
		keys = append(keys, tea.KeyPressMsg{Code: c, Text: string(c)})
	}
	for name, set := range states {
		for _, id := range snapshotPanels {
			for _, key := range keys {
				// q and R are the program's own; a adds a tap by a typed name.
				if key.Text == "q" || key.Text == "R" || (id == PanelTaps && key.Text == "a") {
					continue
				}
				m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
				m.switchPanel(id)
				set(m.panels[id])
				if id == PanelTaps {
					m.panels[id].selectRow("acme/tools", rowKind{})
				}
				got := updateModel(m, key)
				if got.activeModal != nil || got.pendingAction != "" {
					t.Errorf("%s, panel %d: %q opened a dialog on a saved row", name, id, key.String())
				}
				if len(got.tasks.Unfinished()) != 0 {
					t.Errorf("%s, panel %d: %q queued a task on a saved row", name, id, key.String())
				}
				if len(got.batch.selected) != 0 {
					t.Errorf("%s, panel %d: %q selected a saved row", name, id, key.String())
				}
			}
		}
	}
}

// TestHeldKeySaysWhenItWorks: a held key answers with a toast, and the same key
// acts once the live rows have landed.
func TestHeldKeySaysWhenItWorks(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m.switchPanel(PanelFormulae)
	m = sendKey(m, "x")
	if got := lastToastText(m); got != "This list is from 2h ago. Try again when it has updated" {
		t.Errorf("while the read runs the toast is %q", got)
	}
	m = updateModel(m, currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae, Err: errors.New("boom")}))
	m = sendKey(m, "x")
	if got := lastToastText(m); got != "This list is from 2h ago. Press R to update it first" {
		t.Errorf("after a failed read the toast is %q", got)
	}
	live := []brew.Formula{{Name: "jq", FullName: "jq"}}
	m = updateModel(m, currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae, Items: formulaRowNames(live), Formulae: live}))
	m = sendKey(m, "x")
	if m.activeModal == nil {
		t.Error("x opens no dialog on the live rows")
	}
}

// TestStatusBoxShowsTheSavedCounts: the Status box shows what the dashboard beside
// it shows, and a landing before the Status read updates both.
func TestStatusBoxShowsTheSavedCounts(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	if frameRow(plainView(m), "1 ◉ Status", "Updating ∙") == "" {
		t.Errorf("the Status box does not say it is updating:\n%s", plainView(m))
	}
	if got := strings.Join(m.panels[PanelStatus].items, "|"); got != strings.Join(statusRows(m.dashboardStatus()), "|") || got == "" {
		t.Errorf("Status rows = %q, want the dashboard's counts", got)
	}
	live := []brew.Formula{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	m = updateModel(m, currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae, Items: formulaRowNames(live), Formulae: live}))
	if got := m.panels[PanelStatus].items[0]; !strings.HasSuffix(got, "3") {
		t.Errorf("after 3 formulae landed the Status row is %q", got)
	}
}

// TestRefreshReadsSavedPanelsNobodyOpened: with preload off, R reads the saved
// lists too: they are on screen.
func TestRefreshReadsSavedPanelsNobodyOpened(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m = updateModel(m, RefreshMsg{})
	for _, id := range snapshotPanels {
		if !m.panels[id].loading {
			t.Errorf("R does not read saved panel %d", id)
		}
	}
	if m.panels[PanelServices].loading {
		t.Error("R reads Services, which nobody has opened")
	}
}

// TestSavedListsAnswerNoQuestionElsewhere: the installed marks of the dependency
// views and the untap dialog's list carry no age, so they do not use saved rows.
func TestSavedListsAnswerNoQuestionElsewhere(t *testing.T) {
	data := savedFixture()
	data.Formulae.Value = append(data.Formulae.Value, brew.Formula{Name: "x", FullName: "acme/tools/x"})
	m := seededModel(t, &fakeSnapshot{data: data}, testConfig(), 120, 40)
	if got := m.installedList(depFormula); got != nil {
		t.Errorf("a saved list marks dependencies as installed: %v", got)
	}
	if got := installedFromTap(*m, "acme/tools"); got != nil {
		t.Errorf("the untap dialog names saved packages: %v", got)
	}
}

// TestSavedLineIsOnTheDashboardOnly: the dashboard says over its cards that its
// counts are being updated, and the other Status tabs, read live, do not.
func TestSavedLineIsOnTheDashboardOnly(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	if !mainUpdating(m) {
		t.Errorf("the dashboard does not say it is updating:\n%s", plainView(m))
	}
	m = sendKey(m, "l")
	if mainUpdating(m) {
		t.Errorf("the Config tab, read live, has the dashboard's line:\n%s", plainView(m))
	}
}

// TestSavedRowsAreNoClaimAfterAFailedRead: a failed read sets loaded, and opening
// the panel again clears its error, but its rows are still the last session's: the
// header and the Vulns report, which show no age, do not use them.
func TestSavedRowsAreNoClaimAfterAFailedRead(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	for _, id := range []PanelID{PanelFormulae, PanelCasks, PanelOutdated} {
		m.switchPanel(id)
		m = updateModel(m, currentLanding(m, DataLoadedMsg{PanelID: id, Err: errors.New("boom")}))
	}
	if _, ok := m.outdatedFormula("wget"); ok {
		t.Error("the Vulns report reads the saved Outdated list")
	}
	for _, id := range []PanelID{PanelFormulae, PanelCasks, PanelOutdated} {
		m.switchPanel(PanelTaps)
		m.switchPanel(id)
		if n, ok := m.headerCount(id); ok {
			t.Errorf("the header counts %d saved rows of panel %d", n, id)
		}
	}
}

// TestLiveOutdatedRowTakesNothingFromASavedList: the Info of a live Outdated row
// fills in the package from the Formulae or Casks list only when that is live.
func TestLiveOutdatedRowTakesNothingFromASavedList(t *testing.T) {
	data := savedFixture()
	data.Formulae.Value[1].Description = "saved words"
	data.Casks.Value[0].Description = "saved words"
	m := seededModel(t, &fakeSnapshot{data: data}, testConfig(), 120, 40)
	wget, iterm := data.Formulae.Value[1], brew.Cask{Name: "iterm2", Version: "3.5"}
	if got := m.outdatedFormulaInfo(wget, 80); strings.Contains(got, "saved words") {
		t.Errorf("the formula's Info holds saved text:\n%s", got)
	}
	if got := m.outdatedCaskInfo(iterm, 80); strings.Contains(got, "saved words") {
		t.Errorf("the cask's Info holds saved text:\n%s", got)
	}
	live := []brew.Formula{{Name: "wget", Version: "1.24", Description: "live words"}}
	m = updateModel(m, currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae, Items: formulaRowNames(live), Formulae: live}))
	if got := m.outdatedFormulaInfo(wget, 80); !strings.Contains(got, "live words") {
		t.Errorf("the live list is not used:\n%s", got)
	}
}

// TestCopyOfSavedRowsSaysTheirAge: the copied text says how old it is.
func TestCopyOfSavedRowsSaysTheirAge(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m.switchPanel(PanelFormulae)
	if got := m.copyText(); !strings.HasPrefix(got, "Showing data from 2h ago\n") {
		t.Errorf("the copy does not start with its age:\n%s", got)
	}
	m.switchPanel(PanelStatus)
	if got := m.copyText(); !strings.HasPrefix(got, "Showing data from 2h ago\n") {
		t.Errorf("the dashboard's copy does not start with its age:\n%s", got)
	}
}

// TestNarrowBoxesKeepTheAge: at 80 columns every saved box shows how old its rows
// are, after a failed read and at rest, and the spinner while a read runs.
func TestNarrowBoxesKeepTheAge(t *testing.T) {
	boxes := map[PanelID]string{PanelFormulae: "2 ∘", PanelCasks: "3 ▣", PanelOutdated: "4 ↑", PanelTaps: "5 ⊕"}
	states := map[string]struct {
		want string
		set  func(p *panelData)
	}{
		"at rest": {"2h", func(*panelData) {}},
		"loading": {"∙∙∙", func(p *panelData) { p.loading = true }},
		"failed":  {"2h", func(p *panelData) { p.loaded, p.err = true, errors.New("boom") }},
	}
	for name, state := range states {
		m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 80, 24)
		for id := range boxes {
			state.set(m.panels[id])
		}
		frame := plainView(m)
		for id, title := range boxes {
			if frameRow(frame, title, state.want) == "" {
				t.Errorf("%s: the box of panel %d does not show its state:\n%s", name, id, frame)
			}
		}
	}
}

// TestNarrowBoxesShowTheDotsWhileReading: at 80 columns the boxes of Taps,
// Services and Search show the spinner's dots while their reads are under way.
func TestNarrowBoxesShowTheDotsWhileReading(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 80, Height: 24})
	boxes := map[PanelID]string{PanelTaps: "5 ⊕", PanelServices: "6 ◎", PanelSearch: "7 ⌕"}
	for id := range boxes {
		m.panels[id].loading = true
	}
	frame := plainView(m)
	for id, title := range boxes {
		if frameRow(frame, title, "∙∙∙") == "" {
			t.Errorf("the box of panel %d does not show the dots:\n%s", id, frame)
		}
	}
}

// TestSavedLineLeavesAnOperationAlone: over an operation "Update failed" would
// read as the operation's own result.
func TestSavedLineLeavesAnOperationAlone(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m.switchPanel(PanelFormulae)
	m = updateModel(m, currentLanding(m, DataLoadedMsg{PanelID: PanelFormulae, Err: errors.New("boom")}))
	m = updateModel(m, TaskStartedMsg{ID: "tap-x/y", Title: "Tap x/y"})
	if frame := plainView(m); strings.Contains(frame, "Update failed") {
		t.Errorf("the saved line is drawn over an operation:\n%s", frame)
	}
}

// TestNarrowestBoxTellsAFailedRead: "Taps & Trust" leaves three cells at 80
// columns. The state shows beside a short age, and by colour beside a longer one.
func TestNarrowestBoxTellsAFailedRead(t *testing.T) {
	label := func(age time.Duration, set func(p *panelData)) string {
		data := savedFixture()
		data.Taps.At = time.Now().Add(-age)
		m := seededModel(t, &fakeSnapshot{data: data}, testConfig(), 80, 24)
		p := m.panels[PanelTaps]
		set(p)
		_, tail := borderHead(borderTitle{full: "5 ⊕ Taps & Trust", bare: "5 Taps & Trust"}, m.sidebarLabel(p), 28)
		return tail
	}
	rest := func(*panelData) {}
	loading := func(p *panelData) { p.loading = true }
	failed := func(p *panelData) { p.loaded, p.err = true, errors.New("boom") }
	for _, tc := range []struct {
		name string
		got  string
		want string
	}{
		{"at rest", label(2*time.Hour, rest), "2h"},
		{"loading", label(2*time.Hour, loading), "∙∙∙"},
		{"failed", label(2*time.Hour, failed), "!2h"},
		{"failed, longer age", label(12*time.Hour, failed), "12h"},
	} {
		if got := strings.TrimSpace(ansi.Strip(tc.got)); got != tc.want {
			t.Errorf("%s: the label is %q, want %q", tc.name, got, tc.want)
		}
	}
	if label(12*time.Hour, failed) == label(12*time.Hour, rest) {
		t.Error("a failed read looks like one at rest")
	}
}

// TestLaunchSaysUpdatingUntilEachPanelIsRead: with preload on, every box a read is
// coming for says so from the first frame, with a snapshot and without one, and
// keeps the spinner going until its read lands.
func TestLaunchSaysUpdatingUntilEachPanelIsRead(t *testing.T) {
	boxes := map[PanelID]string{PanelStatus: "1 ◉", PanelFormulae: "2 ∘", PanelCasks: "3 ▣", PanelOutdated: "4 ↑", PanelTaps: "5 ⊕", PanelServices: "6 ◎"}
	for name, data := range map[string]snapshot.Data{"saved": savedFixture(), "first launch": {}} {
		m := seededModel(t, &fakeSnapshot{data: data}, preloadConfig(), 120, 40)
		frame := plainView(m)
		for id, title := range boxes {
			if frameRow(frame, title, "Updating ∙") == "" {
				t.Errorf("%s: the box of panel %d does not say it is updating:\n%s", name, id, frame)
			}
			if frameRow(frame, title, "2h ago") != "" {
				t.Errorf("%s: the box of panel %d shows an age while it is updating:\n%s", name, id, frame)
			}
		}
		if !mainUpdating(m) {
			t.Errorf("%s: the dashboard does not say it is updating:\n%s", name, frame)
		}
		for _, id := range []PanelID{PanelStatus, PanelFormulae, PanelCasks, PanelOutdated, PanelTaps, PanelServices} {
			m.panels[id].loading = false
		}
		m.doctorPending = false
		if !m.spinning() {
			t.Errorf("%s: the spinner stops before the preload has started", name)
		}
	}
}

// TestOnlyPanelsWithAReadComingSayUpdating: before the preload starts, a panel that
// has landed already and Search, which the preload never reads, do not say it.
func TestOnlyPanelsWithAReadComingSayUpdating(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, preloadConfig(), 120, 40)
	m.switchPanel(PanelTaps)
	m = updateModel(m, currentLanding(m, DataLoadedMsg{PanelID: PanelTaps}))
	if m.preload.started {
		t.Fatal("the preload has started, so the test has nothing to check")
	}
	for _, id := range []PanelID{PanelTaps, PanelSearch} {
		if got := plainLine(m.sidebarLabel(m.panels[id]).full); strings.Contains(got, "Updating") {
			t.Errorf("panel %d has no read coming and says %q", id, got)
		}
	}
}
