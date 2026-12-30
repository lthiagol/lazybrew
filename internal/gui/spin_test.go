package gui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/config"
	"lazybrew/internal/gui/modal"
)

// spinnerTickCap stops a feed of the launch when the spinner never goes idle, so
// a chain that keeps ticking fails the test instead of hanging it.
const spinnerTickCap = 50

// fastSpinner makes the spinner's frames come every few milliseconds, so a tick
// that is pending shows within feedWait.
func fastSpinner(m *Model) *Model {
	m.spinner.Spinner.FPS = 5 * time.Millisecond
	return m
}

// idleModel is a sized model with nothing loading, running or counting time.
func idleModel(t *testing.T) *Model {
	t.Helper()
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 120, Height: 40})
	m.doctorPending = false
	m.spinTicking = false
	return m
}

// isSpinnerTick is whether msg is a tick of the spinner.
func isSpinnerTick(msg tea.Msg) bool {
	_, ok := msg.(spinner.TickMsg)
	return ok
}

// feedSpinner feeds the messages of cmd back through Update, the spinner's ticks
// included, until nothing is left or the spinner has ticked spinnerTickCap times.
func feedSpinner(m *Model, cmd tea.Cmd, ticks *int) *Model {
	if cmd == nil {
		return m
	}
	msg, ok := runWithin(cmd, feedWait)
	if !ok {
		return m
	}
	if batch, isBatch := msg.(tea.BatchMsg); isBatch {
		for _, c := range batch {
			m = feedSpinner(m, c, ticks)
		}
		return m
	}
	if isSpinnerTick(msg) {
		*ticks++
		if *ticks > spinnerTickCap {
			return m
		}
	}
	nm, next := m.Update(msg)
	return feedSpinner(asModel(nm), next, ticks)
}

// messagesOf runs the leaves of cmd and returns every message that comes back
// within feedWait. A timer that has not fired yet returns nothing.
func messagesOf(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg, ok := runWithin(cmd, feedWait)
	if !ok {
		return nil
	}
	if batch, isBatch := msg.(tea.BatchMsg); isBatch {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, messagesOf(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func TestNewModelHasTheSpinnerTickInFlight(t *testing.T) {
	m := New(brew.NewClient(brewtest.NewMockRunner()), testConfig())
	if !m.spinTicking {
		t.Fatal("a new model has Init's spinner tick in flight; spinTicking must say so")
	}
}

func TestSpinningIsFalseWhenNothingIsOnScreen(t *testing.T) {
	m := idleModel(t)
	if m.spinning() {
		t.Fatal("an idle model spins")
	}
	if cmd := m.spinCmd(); cmd != nil {
		t.Fatal("an idle model starts the spinner's chain")
	}
}

// TestSpinningIsTrueForEachStateAlone sets one state on an idle model and checks
// that it alone keeps the spinner going.
func TestSpinningIsTrueForEachStateAlone(t *testing.T) {
	cases := []struct {
		name string
		set  func(t *testing.T) *Model
	}{
		{"panel loading", func(t *testing.T) *Model {
			m := idleModel(t)
			m.panels[PanelStatus].loading = true
			return m
		}},
		{"refresh in flight", func(t *testing.T) *Model {
			m := idleModel(t)
			m.refreshing = 1
			return m
		}},
		{"update running", func(t *testing.T) *Model {
			m := idleModel(t)
			m.isUpdating = true
			return m
		}},
		{"doctor pending", func(t *testing.T) *Model {
			m := idleModel(t)
			m.doctorPending = true
			return m
		}},
		{"read shown in the log only", func(t *testing.T) *Model {
			m := idleModel(t)
			m.logOnlyReads = 1
			return m
		}},
		{"quitting", func(t *testing.T) *Model {
			m := idleModel(t)
			m.quitting = true
			return m
		}},
		{"vulns check running", func(t *testing.T) *Model {
			m := idleModel(t)
			m.vulns = vulnsState{status: vulnsRunning}
			return m
		}},
		{"operation running", func(t *testing.T) *Model {
			m := idleModel(t)
			m.opState = &Operation{Status: opRunning, Started: time.Now()}
			return m
		}},
		{"tab read in flight", func(t *testing.T) *Model {
			m := idleModel(t)
			m.tabFetching["1:0:x"] = 1
			return m
		}},
		{"cleanup preview read in flight", func(t *testing.T) *Model {
			m := idleModel(t)
			m.previews.cleanupFetching = true
			return m
		}},
		{"dependency check pending", func(t *testing.T) *Model {
			m := idleModel(t)
			m.activeModal = modal.NewConfirmModal(modal.ActionDanger, "Uninstall", "Uninstall bash?").
				WithPending("Checking what depends on bash…")
			return m
		}},
		{"Uses tab waiting for the cursor", func(t *testing.T) *Model {
			m := formulaWithDeps(t)
			m.doctorPending = false
			m.activeTab = formulaUsesTab
			return m
		}},
		{"Files tab waiting for the cursor", func(t *testing.T) *Model {
			m := formulaWithDeps(t)
			m.doctorPending = false
			m.activeTab = formulaFilesTab
			return m
		}},
		{"Status config tab waiting", func(t *testing.T) *Model {
			m := idleModel(t)
			m.panels[PanelStatus].loaded = true
			m.activeTab = statusConfigTab
			return m
		}},
		{"Cleanup preview waiting", func(t *testing.T) *Model {
			m := idleModel(t)
			m.activeTab = statusCleanupTab
			return m
		}},
		{"Unused preview waiting", func(t *testing.T) *Model {
			m := idleModel(t)
			m.activeTab = statusUnusedTab
			return m
		}},
		{"log being read", func(t *testing.T) *Model {
			m := logsModel(t, 120, 40, "/x/out.log", "/x/err.log")
			m.doctorPending = false
			m.logs.loaded = false
			return m
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if m := tc.set(t); !m.spinning() {
				t.Fatalf("%s alone: spinning() = false, want true", tc.name)
			}
		})
	}
}

// TestSpinningStopsWhenTheTabHasItsContent: the Uses tab spins until its read has
// content, and stops then.
func TestSpinningStopsWhenTheTabHasItsContent(t *testing.T) {
	m := formulaWithDeps(t)
	m.doctorPending = false
	m.activeTab = formulaUsesTab
	if !m.spinning() {
		t.Fatal("the Uses tab with no content must spin")
	}
	m.tabContent[tabKey(PanelFormulae, formulaUsesTab, tabItemName(m.panels[PanelFormulae]))] = "used by bash"
	if m.spinning() {
		t.Fatal("the Uses tab with its content still spins")
	}
}

// TestSpinnerTickWhenIdleArmsNothing: a tick that lands with nothing spinning
// ends the chain and returns no command.
func TestSpinnerTickWhenIdleArmsNothing(t *testing.T) {
	m := idleModel(t)
	m.spinTicking = true
	nm, cmd := m.Update(m.spinner.Tick())
	if cmd != nil {
		t.Fatal("an idle tick armed a command")
	}
	if got := asModel(nm); got.spinTicking {
		t.Fatal("an idle tick left spinTicking set")
	}
}

// TestSpinnerTickWhileBusyArmsOneTick: while something spins, a tick arms exactly
// one next tick, and that tick arrives.
func TestSpinnerTickWhileBusyArmsOneTick(t *testing.T) {
	m := fastSpinner(idleModel(t))
	m.refreshing = 1
	m.spinTicking = true
	nm, cmd := m.Update(m.spinner.Tick())
	if cmd == nil {
		t.Fatal("a busy tick armed no next tick")
	}
	if got := asModel(nm); !got.spinTicking {
		t.Fatal("a busy tick cleared spinTicking")
	}
	msg, ok := runWithin(cmd, time.Second)
	if !ok || !isSpinnerTick(msg) {
		t.Fatalf("the armed tick = %T (returned %v), want one spinner.TickMsg", msg, ok)
	}
}

// TestSpinnerStartsAgainOnEachTrigger: from idle, each of these starts the chain.
func TestSpinnerStartsAgainOnEachTrigger(t *testing.T) {
	cases := []struct {
		name string
		from func(t *testing.T) *Model
		msg  func(m *Model) tea.Msg
	}{
		{"refresh", idleModel, func(*Model) tea.Msg { return RefreshMsg{} }},
		{"task start", idleModel, func(*Model) tea.Msg { return TaskStartedMsg{ID: "t1", Title: "install"} }},
		{"d", idleModel, func(*Model) tea.Msg { return tea.KeyPressMsg{Code: 'd', Text: "d"} }},
		{"v", idleModel, func(*Model) tea.Msg { return tea.KeyPressMsg{Code: 'v', Text: "v"} }},
		{"search", func(t *testing.T) *Model {
			m := idleModel(t)
			m.activePanel = PanelSearch
			m.searchInput.SetValue("git")
			m.searchInput.Focus()
			return m
		}, func(*Model) tea.Msg { return tea.KeyPressMsg{Code: tea.KeyEnter} }},
		// The cursor has rested on a row the Uses tab reads (tabSettledMsg).
		{"tab read", func(t *testing.T) *Model {
			m := formulaWithDeps(t)
			m.doctorPending = false
			m.activeTab = formulaUsesTab
			return m
		}, func(m *Model) tea.Msg { return tabSettledMsg{gen: m.tabSettle} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.from(t)
			m.spinTicking = false
			nm, cmd := m.Update(tc.msg(m))
			if got := asModel(nm); !got.spinTicking {
				t.Fatalf("%s did not start the spinner's chain", tc.name)
			}
			if cmd == nil {
				t.Fatalf("%s returned no command", tc.name)
			}
		})
	}
}

// TestSpinnerFlagSurvivesValueAndPointer: followSpin sets the flag on the model
// it returns, whether the update returned a value or a pointer.
func TestSpinnerFlagSurvivesValueAndPointer(t *testing.T) {
	v := idleModel(t)
	v.refreshing = 1
	v.spinTicking = false

	nv, cmd := followSpin(*v, nil)
	if got, ok := nv.(Model); !ok || !got.spinTicking {
		t.Fatalf("value model returned %T with spinTicking unset", nv)
	}
	if cmd == nil {
		t.Fatal("value model started no tick")
	}

	p := *v
	np, cmd := followSpin(&p, nil)
	if got, ok := np.(*Model); !ok || !got.spinTicking {
		t.Fatalf("pointer model returned %T with spinTicking unset", np)
	}
	if cmd == nil {
		t.Fatal("pointer model started no tick")
	}
}

// TestManyMessagesWhileBusyKeepOneChain: messages that come while the chain runs
// start no second chain, and each tick arms exactly one next tick.
func TestManyMessagesWhileBusyKeepOneChain(t *testing.T) {
	m := fastSpinner(idleModel(t))
	m.refreshing = 1
	m.spinTicking = true
	for i := 0; i < 50; i++ {
		nm, cmd := m.Update(SearchDoneMsg{gen: -1})
		m = asModel(nm)
		for _, msg := range messagesOf(cmd) {
			if isSpinnerTick(msg) {
				t.Fatalf("message %d started a second spinner chain", i)
			}
		}
	}
	msg := m.spinner.Tick()
	for i := 0; i < 5; i++ {
		nm, cmd := m.Update(msg)
		m = asModel(nm)
		if cmd == nil {
			t.Fatalf("tick %d armed nothing while busy", i)
		}
		got, ok := runWithin(cmd, time.Second)
		if !ok || !isSpinnerTick(got) {
			t.Fatalf("tick %d armed %T, want one spinner.TickMsg", i, got)
		}
		msg = got
	}
}

// TestLaunchEndsWithNoSpinnerTickPending: the launch reads land, and the spinner's
// chain ends with them; no tick is left to come.
func TestLaunchEndsWithNoSpinnerTickPending(t *testing.T) {
	m := fastSpinner(New(brew.NewClient(brewtest.NewMockRunner()), testConfig()))
	ticks := 0
	m = feedSpinner(m, m.Init(), &ticks)
	if ticks > spinnerTickCap {
		t.Fatalf("the spinner ticked %d times and never went idle", ticks)
	}
	if m.spinTicking || m.spinning() {
		t.Fatalf("after the launch reads landed: spinTicking=%v spinning=%v, want both false",
			m.spinTicking, m.spinning())
	}
}

// TestUpdateTickerRunsUnderEveryUpdateOnStart: the update ticker redraws the
// header's "updated … ago" under each update_on_start setting.
func TestUpdateTickerRunsUnderEveryUpdateOnStart(t *testing.T) {
	old := updateTickInterval
	updateTickInterval = 5 * time.Millisecond
	t.Cleanup(func() { updateTickInterval = old })
	for _, setting := range []config.UpdateMode{config.UpdateAlways, config.UpdateAuto, config.UpdateNever} {
		t.Run(string(setting), func(t *testing.T) {
			cfg := testConfig()
			cfg.Brew.UpdateOnStart = setting
			m := New(brew.NewClient(brewtest.NewMockRunner()), cfg)
			found := false
			for _, msg := range messagesOf(m.Init()) {
				if _, ok := msg.(UpdateTickMsg); ok {
					found = true
				}
			}
			if !found {
				t.Fatalf("update_on_start=%s: Init starts no update ticker", setting)
			}
		})
	}
}

// TestUpdateTickLandsWhenTheAgeTurns: the header is redrawn once a minute, at the
// moment its age changes.
func TestUpdateTickLandsWhenTheAgeTurns(t *testing.T) {
	now := time.Now()
	for age, want := range map[time.Duration]time.Duration{
		0:                 time.Minute,
		50 * time.Second:  10 * time.Second,
		150 * time.Second: 30 * time.Second,
		-time.Hour:        time.Minute, // a clock set back
	} {
		m := Model{lastUpdate: now.Add(-age)}
		if got := m.updateTickDelay(now); got != want {
			t.Errorf("at age %v the next tick is in %v, want %v", age, got, want)
		}
	}
	if got := (Model{}).updateTickDelay(now); got != time.Minute {
		t.Errorf("with no update known the next tick is in %v, want a minute", got)
	}
}

// TestSpinnerRunsWhileALogOnlyReadIsOut: the leaves and the info of a Search row
// show only as a running row in the Log box, so the screen keeps drawing until
// they land, however they land.
func TestSpinnerRunsWhileALogOnlyReadIsOut(t *testing.T) {
	info := func(m *Model) tea.Cmd { return m.fetchSelectedSearchInfo() }
	leaves := func(m *Model) tea.Cmd {
		nm, cmd := m.toggleLeaves()
		*m = *asModel(nm)
		return cmd
	}
	cases := []struct {
		name  string
		panel PanelID
		start func(m *Model) tea.Cmd
		meet  func(m *Model) // what happens while the read is out
	}{
		{"leaves", PanelFormulae, leaves, func(*Model) {}},
		{"search info", PanelSearch, info, func(*Model) {}},
		{"search info, dropped as stale", PanelSearch, info, func(m *Model) { m.searchGen++ }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := idleModel(t)
			m.client = brew.NewClient(brewtest.NewMockRunner())
			m.activePanel = tc.panel
			if tc.panel == PanelSearch {
				m.searchResults = []brew.SearchResult{{Name: "jq", IsFormula: true}}
				m.panels[PanelSearch].items = []string{"jq"}
			}
			cmd := tc.start(m)
			if !m.spinning() {
				t.Fatal("nothing draws while the read is out")
			}
			tc.meet(m)
			nm, _ := m.update(cmd())
			if got := asModel(nm); got.logOnlyReads != 0 {
				t.Errorf("%d reads still counted after the landing", got.logOnlyReads)
			}
		})
	}
}

// TestLogSpinnerTurnsAfterAServiceChange: moving to another service resets the
// log view in followLogs, and the spinner it then draws has a tick.
func TestLogSpinnerTurnsAfterAServiceChange(t *testing.T) {
	m := logsModel(t, 140, 40, writeLog(t, "out.log", "one"), writeLog(t, "err.log", "two"))
	m.doctorPending = false
	m.panels[PanelStatus].loading = false
	m.logs.loaded = true
	m.spinTicking = false
	info := m.panels[PanelServices].serviceInfo
	for i := range info {
		info[i].LogPath = writeLog(t, info[i].Name+".log", "line")
	}
	m = updateModel(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.logs.loaded {
		t.Fatal("the move did not reset the log view")
	}
	if !m.spinTicking {
		t.Error("the log's spinner is drawn with no tick")
	}
}

// TestSpinnerFramesKeepOneWidth: every frame of the spinner is 3 cells, so the
// label beside it does not move as the frames turn.
func TestSpinnerFramesKeepOneWidth(t *testing.T) {
	m := idleModel(t)
	want := ansi.StringWidth(m.busyText("Updating"))
	for range m.spinner.Spinner.Frames {
		for _, f := range m.spinner.Spinner.Frames {
			if w := ansi.StringWidth(f); w != 3 {
				t.Fatalf("spinner frame %q is %d cells, want 3", f, w)
			}
		}
		if got := ansi.StringWidth(m.busyText("Updating")); got != want {
			t.Fatalf("the label is %d cells on one frame and %d on another", want, got)
		}
		m.spinner, _ = m.spinner.Update(spinner.TickMsg{})
	}
}

// TestRunningStepMarkIsOneMiniDotFrame: a running step's mark is one cell wide,
// a frame of spinner.MiniDot, and moves on with each spinner tick.
func TestRunningStepMarkIsOneMiniDotFrame(t *testing.T) {
	m := idleModel(t)
	op := &Operation{Status: opRunning, Started: time.Now()}
	m.opState = op
	first := ansi.Strip(m.stepMark(op, true))
	if w := ansi.StringWidth(first); w != 1 {
		t.Fatalf("running step mark %q is %d cells, want 1", first, w)
	}
	if !slices.Contains(spinner.MiniDot.Frames, first) {
		t.Fatalf("running step mark %q is not a spinner.MiniDot frame", first)
	}
	m = updateModel(m, spinner.TickMsg{})
	second := ansi.Strip(m.stepMark(op, true))
	if second == first || !slices.Contains(spinner.MiniDot.Frames, second) {
		t.Fatalf("running step mark after a tick = %q, want a MiniDot frame other than %q", second, first)
	}
}

// TestHeaderSaysRefreshingAndUpdatingWithTheDots: the header's refresh and update
// say their word and the spinner's dots from the first frame.
func TestHeaderSaysRefreshingAndUpdatingWithTheDots(t *testing.T) {
	m := idleModel(t)
	m.refreshing = 1
	if plain := plainLine(m.renderHeader()); !strings.Contains(plain, "Refreshing ∙∙∙") {
		t.Errorf("header while refreshing = %q, want Refreshing ∙∙∙", plain)
	}
	m.refreshing = 0
	m.isUpdating = true
	if plain := plainLine(m.renderHeader()); !strings.Contains(plain, "Updating ∙∙∙") {
		t.Errorf("header while updating = %q, want Updating ∙∙∙", plain)
	}
}

// TestUpdateTickerWaitsForTheAgeToTurn: the ticker's command waits the delay, not a
// whole interval, which is a minute here.
func TestUpdateTickerWaitsForTheAgeToTurn(t *testing.T) {
	m := newTestModel()
	m.lastUpdate = time.Now().Add(-time.Minute + 20*time.Millisecond)
	done := make(chan tea.Msg, 1)
	go func() { done <- m.updateTickerCmd()() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the tick did not land when the age turned")
	}
}
