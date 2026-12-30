package gui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/gui/task"
)

// LB-45: brew doctor is its own read, so the Status dashboard lands without it.

// doctorWarnings is n brew doctor warnings, titled Warning 1 to Warning n.
func doctorWarnings(n int) []brew.DoctorWarning {
	out := make([]brew.DoctorWarning, n)
	for i := range out {
		out[i] = brew.DoctorWarning{Title: fmt.Sprintf("Warning %d", i+1), Details: "Run brew doctor."}
	}
	return out
}

func dashView(t *testing.T, m *Model) string {
	t.Helper()
	return ansi.Strip(m.renderDashboard(140, 60))
}

// TestDashboardLandsBeforeDoctor: with a doctor that blocks, the dashboard read
// still returns, its counts draw, and Health shows doctor running.
func TestDashboardLandsBeforeDoctor(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	r := newStatusMockRunner(func(ctx context.Context, args ...string) ([]byte, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil, ctx.Err()
	})
	client := brew.NewClient(r)

	done := make(chan tea.Msg, 1)
	go func() { done <- fetchStatusData(client, false)() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the dashboard read waited for brew doctor")
	}

	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m = updateModel(m, msg)
	out := dashView(t, m)
	if !strings.Contains(out, "Formulae:  0 installed") {
		t.Fatalf("the dashboard counts should draw before doctor lands, got:\n%s", out)
	}
	if !strings.Contains(out, "Running doctor ∙") {
		t.Fatalf("Health should show doctor running, got:\n%s", out)
	}
	if strings.Contains(out, "press d to run doctor") {
		t.Fatalf("a pending doctor must not ask for a run, got:\n%s", out)
	}
}

// TestDoctorLandingFillsHealth: the doctor read fills the Health card, and a
// later dashboard landing keeps it.
func TestDoctorLandingFillsHealth(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen, warnings: doctorWarnings(2)})
	if out := dashView(t, m); !strings.Contains(out, "2 warnings") || strings.Contains(out, "Running doctor ∙") {
		t.Fatalf("Health should show the doctor's 2 warnings, got:\n%s", out)
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, Summary: dashboardSummary(), Items: statusRows(dashboardSummary())}))
	if out := dashView(t, m); !strings.Contains(out, "2 warnings") {
		t.Fatalf("a dashboard landing wiped the doctor result, got:\n%s", out)
	}
}

// TestDoctorFailureReadsUnavailable: a failed or timed-out doctor read shows
// as unavailable with its reason.
func TestDoctorFailureReadsUnavailable(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen, err: errors.New("brew doctor timed out after 1m0s")})
	words := strings.Join(strings.Fields(ansi.Strip(m.healthBody(34))), " ")
	if !strings.Contains(words, "doctor unavailable: brew doctor timed out") {
		t.Fatalf("a timed-out doctor should read unavailable, got:\n%s", words)
	}
}

// TestStaleDoctorDoesNotOverwrite: a doctor result from an earlier read than
// the latest issued is not applied, before or after the newer one lands.
func TestStaleDoctorDoesNotOverwrite(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m.cfg.GUI.AutoRefreshSeconds = 0
	m = updateModel(m, RefreshMsg{})
	if m.doctorGen != 1 {
		t.Fatalf("a refresh should issue doctor read generation 1, got %d", m.doctorGen)
	}
	m = updateModel(m, doctorLoadedMsg{gen: 0, launch: true, warnings: doctorWarnings(5)})
	if out := dashView(t, m); strings.Contains(out, "5 warnings") || !strings.Contains(out, "Running doctor ∙") {
		t.Fatalf("a stale doctor read was applied, got:\n%s", out)
	}
	m = updateModel(m, doctorLoadedMsg{gen: 1, refresh: true})
	m = updateModel(m, doctorLoadedMsg{gen: 0, launch: true, warnings: doctorWarnings(5)})
	if out := dashView(t, m); !strings.Contains(out, "ready to brew") {
		t.Fatalf("the newer doctor result should stay, got:\n%s", out)
	}
}

// TestLaunchDoctorDroppedAfterUpdateRefresh: like the launch dashboard read, a
// launch doctor read that lands after a stale update's refresh is dropped.
func TestLaunchDoctorDroppedAfterUpdateRefresh(t *testing.T) {
	m := newTestModel()
	m.launchStale, m.updateRefreshed = true, true
	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen, launch: true, warnings: doctorWarnings(3)})
	if !m.doctorPending || m.status.Doctor.Known {
		t.Fatal("a launch doctor read after the update's refresh was applied")
	}
}

// TestPreloadStartsWithoutDoctor: the preload starts on the Status landing,
// while the doctor read is still out.
func TestPreloadStartsWithoutDoctor(t *testing.T) {
	m := newTestModel()
	m.cfg.GUI.Preload = true
	m = updateModel(m, statusLoaded())
	if !m.doctorPending {
		t.Fatal("doctor should still be pending")
	}
	if !m.preload.started {
		t.Fatal("the preload should start on the Status landing without doctor")
	}
}

// TestRefreshToastWaitsForDoctor: "Data refreshed" fires only once the
// refresh's doctor read has landed too.
func TestRefreshToastWaitsForDoctor(t *testing.T) {
	m := newTestModel()
	m.cfg.GUI.AutoRefreshSeconds = 0
	m = updateModel(m, RefreshMsg{})
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, refresh: true}))
	if lastToast(m) == "Data refreshed" {
		t.Fatal("\"Data refreshed\" toasted before doctor landed")
	}
	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen, refresh: true})
	if lastToast(m) != "Data refreshed" {
		t.Fatalf("last toast = %q after doctor landed, want \"Data refreshed\"", lastToast(m))
	}
}

// One doctor run fills the Health card and the Doctor tab from the same result.
func TestOneDoctorRunFillsCardAndTab(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m.activeTab = statusDoctorTab
	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen, warnings: doctorWarnings(2)})
	if card := ansi.Strip(m.healthBody(34)); !strings.Contains(card, "2 warnings") {
		t.Fatalf("Health should show the run's 2 warnings, got:\n%s", card)
	}
	tab := ansi.Strip(m.renderContent(100, 30))
	if !strings.Contains(tab, "Warning 1") || !strings.Contains(tab, "Warning 2") {
		t.Fatalf("the Doctor tab should show the run's warnings, got:\n%s", tab)
	}
}

// A failed run shows its error in the Health card and on the Doctor tab.
func TestDoctorErrorShowsInCardAndTab(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m.activeTab = statusDoctorTab
	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen, err: errors.New("brew doctor timed out after 1m0s")})
	const want = "doctor unavailable: brew doctor timed out after 1m0s"
	card := strings.Join(strings.Fields(ansi.Strip(m.healthBody(34))), " ")
	if !strings.Contains(card, want) {
		t.Errorf("Health should show the error, got:\n%s", card)
	}
	tab := strings.Join(strings.Fields(ansi.Strip(m.renderContent(140, 30))), " ")
	if !strings.Contains(tab, want) {
		t.Errorf("the Doctor tab should show the error, got:\n%s", tab)
	}
}

// d while the launch run is out starts a newer run: whichever result lands
// first, the run that was issued last is the one both show.
func TestDNewerDoctorRunWinsOverPendingLaunchRun(t *testing.T) {
	for _, newerFirst := range []bool{false, true} {
		m := sendKey(newTestModel(), "d")
		if m.doctorGen != 1 || !m.doctorPending {
			t.Fatalf("d should start run 1 and leave it pending, got gen %d pending %v", m.doctorGen, m.doctorPending)
		}
		older := doctorLoadedMsg{gen: 0, launch: true, warnings: doctorWarnings(5)}
		newer := doctorLoadedMsg{gen: 1, warnings: doctorWarnings(2)}
		if newerFirst {
			m = updateModel(m, newer)
			m = updateModel(m, older)
		} else {
			m = updateModel(m, older)
			if !m.doctorPending {
				t.Fatal("the stale launch run ended the pending run")
			}
			m = updateModel(m, newer)
		}
		if card := ansi.Strip(m.healthBody(34)); !strings.Contains(card, "2 warnings") {
			t.Errorf("newerFirst=%v: Health should show the newer run, got:\n%s", newerFirst, card)
		}
		tab := ansi.Strip(m.renderContent(100, 30))
		if strings.Contains(tab, "Warning 3") || !strings.Contains(tab, "Warning 2") {
			t.Errorf("newerFirst=%v: the Doctor tab should show the newer run, got:\n%s", newerFirst, tab)
		}
	}
}

// Opening the Doctor tab starts a run only when no run has answered and none is
// pending.
func TestOpeningDoctorTabStartsARunOnlyWhenNoneAnswered(t *testing.T) {
	open := func(m *Model) tea.Cmd {
		m.activeTab = statusConfigTab
		return m.nextTab()
	}

	pending := newTestModel()
	if cmd := open(pending); cmd != nil || pending.doctorGen != 0 {
		t.Fatalf("opening the tab while a run is pending started one (gen %d)", pending.doctorGen)
	}

	idle := newTestModel()
	idle.doctorPending = false
	if cmd := open(idle); cmd == nil || idle.doctorGen != 1 || !idle.doctorPending {
		t.Fatalf("opening the tab with no run answered should start run 1, got gen %d pending %v", idle.doctorGen, idle.doctorPending)
	}

	answered := updateModel(newTestModel(), doctorLoadedMsg{gen: 0, warnings: doctorWarnings(1)})
	if cmd := open(answered); cmd != nil || answered.doctorGen != 0 {
		t.Fatalf("opening the tab after a run answered started one (gen %d)", answered.doctorGen)
	}
}

// y copies the whole Doctor tab, every warning in full.
func TestYCopiesEveryDoctorWarning(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 80, Height: 10})
	m.activeTab = statusDoctorTab
	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen, warnings: doctorWarnings(20)})
	text := m.copyText()
	for _, want := range []string{"Warning 1\n", "Warning 20\nRun brew doctor."} {
		if !strings.Contains(text, want) {
			t.Errorf("the copy should hold %q, got:\n%s", want, text)
		}
	}
}

// A doctor run is capped at brewDoctorTimeout, 60 s.
func TestDoctorTimeoutIsSixtySeconds(t *testing.T) {
	if brewDoctorTimeout != 60*time.Second {
		t.Fatalf("brewDoctorTimeout = %v, want 60s", brewDoctorTimeout)
	}
}

// fetchDoctor ends a run that outlasts its cap with the timeout, so the cap is
// the one brewDoctorTimeout names. The cap is shortened here, not waited for.
func TestDoctorRunEndsAtItsCap(t *testing.T) {
	old := brewDoctorTimeout
	brewDoctorTimeout = 20 * time.Millisecond
	t.Cleanup(func() { brewDoctorTimeout = old })
	release := make(chan struct{})
	defer close(release)
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		<-release
		return nil, brewtest.ErrTest
	}
	start := time.Now()
	msg := fetchDoctor(brew.NewClient(r), 0)().(doctorLoadedMsg)
	if msg.err == nil || !strings.Contains(msg.err.Error(), "timed out") {
		t.Fatalf("a run past its cap should time out, got %v", msg.err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("the run ended after %v, not at its 20ms cap", elapsed)
	}
}

// While a newer run is out, the tab keeps the last result and says that doctor
// is running, as the Health card does.
func TestDoctorTabSaysWhenItRunsAgain(t *testing.T) {
	m := updateModel(newTestModel(), doctorLoadedMsg{warnings: doctorWarnings(1)})
	if got := ansi.Strip(m.doctorTabView()); strings.Contains(got, "Running doctor ∙") {
		t.Fatalf("no run is out, got:\n%s", got)
	}
	m = sendKey(m, "d")
	if got := ansi.Strip(m.doctorTabView()); !strings.Contains(got, "Running doctor again ∙") || !strings.Contains(got, "Warning 1") {
		t.Fatalf("want the last result under a running line, got:\n%s", got)
	}
}

// d again while d's own run is out starts no second run. A pending launch run, or
// a run a task has ended since, is replaced.
func TestDAgainJoinsItsOwnPendingRun(t *testing.T) {
	m := sendKey(newTestModel(), "d")
	first := m.doctorGen
	m = sendKey(sendKey(m, "d"), "d")
	if m.doctorGen != first || !m.doctorPending {
		t.Fatalf("d again moved the run from %d to %d", first, m.doctorGen)
	}
	m = updateModel(m, TaskCompletedMsg{ID: "cleanup", Title: "Cleanup"})
	m = sendKey(m, "d")
	if m.doctorGen == first {
		t.Fatal("after a task ended, d should run doctor again")
	}
	gen := m.doctorGen
	m = updateModel(m, RefreshMsg{ReloadDiagnostics: true})
	m = sendKey(m, "d")
	if m.doctorGen != gen+1 {
		t.Fatalf("d after R moved the run to %d, want R's own %d", m.doctorGen, gen+1)
	}
}

// doctorCountModel is a model whose R runs brew update, with a mock that counts
// brew doctor. The counter is read once the drained commands have returned.
func doctorCountModel(t *testing.T) (*Model, *atomic.Int32) {
	t.Helper()
	var updates, outdated int32
	doctors := new(atomic.Int32)
	r := launchRunner(brewRepoWithFetchHead(t, time.Now()), &updates, &outdated)
	base := r.ExecuteFn
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "doctor" {
			doctors.Add(1)
			return []byte("Your system is ready to brew."), nil
		}
		return base(ctx, args...)
	}
	return New(brew.NewClient(r), autoConfig()), doctors
}

// TestRWithAnUpdateRunsDoctorOnce: R starts a brew update and a refresh. Doctor
// waits for the refresh at the update's end, however it ends: a run before that
// would be thrown away.
func TestRWithAnUpdateRunsDoctorOnce(t *testing.T) {
	for name, updateErr := range map[string]error{"done": nil, "failed": errors.New("no network"), "cancelled": context.Canceled} {
		t.Run(name, func(t *testing.T) {
			m, doctors := doctorCountModel(t)
			nm, cmd := m.Update(tea.KeyPressMsg{Code: 'R', Text: "R"})
			m = asModel(nm)
			refreshes := collectRefreshMsgs(cmd)
			if len(refreshes) != 1 || !m.isUpdating {
				t.Fatalf("R gave %d refreshes, updating %v; want 1 and an update", len(refreshes), m.isUpdating)
			}
			// A second R while the update runs refreshes too.
			nm, cmd = m.Update(tea.KeyPressMsg{Code: 'R', Text: "R"})
			m = asModel(nm)
			for _, msg := range append(refreshes, collectRefreshMsgs(cmd)...) {
				nm, cmd = m.Update(msg)
				m = asModel(nm)
				for _, landing := range drainCmds(cmd) {
					m = updateModel(m, landing)
				}
			}
			if n := doctors.Load(); n != 0 {
				t.Errorf("doctor ran %d times while the update was running, want 0", n)
			}
			if m.refreshing != 0 {
				t.Errorf("%d reads of the refreshes are still counted once all have landed, want 0", m.refreshing)
			}
			nm, cmd = m.Update(TaskCompletedMsg{ID: "brew-update", Err: updateErr})
			m = asModel(nm)
			for _, msg := range collectRefreshMsgs(cmd) {
				nm, cmd = m.Update(msg)
				m = asModel(nm)
				drainCmds(cmd)
			}
			if n := doctors.Load(); n != 1 {
				t.Errorf("doctor ran %d times by the update's end, want 1", n)
			}
		})
	}
}

// TestRWithARefusedUpdateRunsDoctor: no update runs, so nothing after this refresh
// would run doctor.
func TestRWithARefusedUpdateRunsDoctor(t *testing.T) {
	m, doctors := doctorCountModel(t)
	m.tasks = task.NewManager(1)
	if _, err := m.tasks.Enqueue(&task.Task{ID: "parked"}); err != nil {
		t.Fatal(err)
	}
	nm, cmd := m.Update(tea.KeyPressMsg{Code: 'R', Text: "R"})
	m = asModel(nm)
	if m.isUpdating {
		t.Fatal("the update was not refused")
	}
	for _, msg := range collectRefreshMsgs(cmd) {
		nm, cmd = m.Update(msg)
		m = asModel(nm)
		drainCmds(cmd)
	}
	if n := doctors.Load(); n != 1 {
		t.Errorf("doctor ran %d times after a refused update, want 1", n)
	}
}

// TestDDuringAnUpdateStartsItsOwnDoctor: R during an update starts no doctor, so a
// run that was pending before it is not the answer d asks for.
func TestDDuringAnUpdateStartsItsOwnDoctor(t *testing.T) {
	m, _ := doctorCountModel(t)
	m.activePanel = PanelStatus
	m.startDoctor()
	pending := m.doctorGen
	nm, cmd := m.Update(tea.KeyPressMsg{Code: 'R', Text: "R"})
	m = asModel(nm)
	for _, msg := range collectRefreshMsgs(cmd) {
		m = updateModel(m, msg)
	}
	if !m.isUpdating || m.doctorGen != pending {
		t.Fatalf("after R: updating %v, doctor run %d; want an update and run %d still", m.isUpdating, m.doctorGen, pending)
	}
	m = sendKey(m, "d")
	if m.doctorGen != pending+1 {
		t.Errorf("d left doctor on run %d, want a new run %d", m.doctorGen, pending+1)
	}
}
