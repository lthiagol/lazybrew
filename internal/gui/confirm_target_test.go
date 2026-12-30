package gui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/gui/modal"
)

// A taps dialog or menu acts on the tap or item it named. The refreshes below
// remove the named row, so the cursor lands on another one before the answer.

// wantSingleCall fails unless the mock recorded exactly one brew call, want.
func wantSingleCall(t *testing.T, calls [][]string, want ...string) {
	t.Helper()
	if len(calls) != 1 || strings.Join(calls[0], " ") != strings.Join(want, " ") {
		t.Fatalf("brew calls = %v, want [%s]", calls, strings.Join(want, " "))
	}
}

// wantCursorOn fails unless the Taps cursor is on the tap called name.
func wantCursorOn(t *testing.T, m *Model, name string) {
	t.Helper()
	if got := m.panels[PanelTaps].selectedName(); got != name {
		t.Fatalf("cursor = %q, want %q: the refresh did not move the row under the dialog", got, name)
	}
}

// selectTrustedRow puts the Taps cursor on the first trusted item.
func selectTrustedRow(t *testing.T, p *panelData) {
	t.Helper()
	for i := range p.tapRows {
		p.selected = i
		if p.selectedTrusted() != nil {
			return
		}
	}
	t.Fatal("the Taps list has no trusted row")
}

func TestUntapActsOnTheTapTheDialogNamed(t *testing.T) {
	m, calls := tapsActionModel(t, []brew.Tap{untrustedTap("a/one"), untrustedTap("b/two")})
	m, _ = pressKeyOn(m, "x")
	if _, ok := m.activeModal.(*modal.ConfirmModal); !ok {
		t.Fatalf("x opened %T, want the untap confirm", m.activeModal)
	}
	m = updateModel(m, landed(m, landedTaps("b/two")))
	wantCursorOn(t, m, "b/two")
	confirmAndRun(t, m)
	wantSingleCall(t, *calls, "untap", "a/one")
}

func TestRepairActsOnTheTapTheDialogNamed(t *testing.T) {
	m, calls := tapsActionModel(t, []brew.Tap{untrustedTap("a/one"), untrustedTap("b/two")})
	m, _ = pressKeyOn(m, "r")
	if _, ok := m.activeModal.(*modal.ConfirmModal); !ok {
		t.Fatalf("r opened %T, want the repair confirm", m.activeModal)
	}
	m = updateModel(m, landed(m, landedTaps("b/two")))
	wantCursorOn(t, m, "b/two")
	confirmAndRun(t, m)
	wantSingleCall(t, *calls, "tap", "--repair", "a/one")
}

func TestUntrustTapActsOnTheTapTheDialogNamed(t *testing.T) {
	m, calls := tapsActionModel(t, []brew.Tap{trustedTap("a/one"), trustedTap("b/two")})
	m, _ = pressKeyOn(m, "t")
	if _, ok := m.activeModal.(*modal.ConfirmModal); !ok {
		t.Fatalf("t opened %T, want the untrust confirm", m.activeModal)
	}
	m = updateModel(m, landed(m, landedTaps("b/two")))
	wantCursorOn(t, m, "b/two")
	confirmAndRun(t, m)
	wantSingleCall(t, *calls, "untrust", "a/one")
}

func TestUntrustItemActsOnTheItemTheDialogNamed(t *testing.T) {
	m, calls := tapsActionModel(t, []brew.Tap{trustedTap("a/one")})
	p := m.panels[PanelTaps]
	p.trusted = []brew.TrustEntry{{Name: "a/one/tool", Type: brew.TrustTypeFormula, Tap: "a/one"}}
	p.setTapRows()
	selectTrustedRow(t, p)
	m, _ = pressKeyOn(m, "t")
	if _, ok := m.activeModal.(*modal.ConfirmModal); !ok {
		t.Fatalf("t on a trusted item opened %T, want the untrust confirm", m.activeModal)
	}
	m = updateModel(m, landed(m, landedTaps("a/one")))
	if m.panels[PanelTaps].selectedTrusted() != nil {
		t.Fatal("the refresh should have removed the trusted row under the cursor")
	}
	confirmAndRun(t, m)
	wantSingleCall(t, *calls, "untrust", "--formula", "a/one/tool")
}

func TestTrustTapFromMenuActsOnTheTapTheMenuNamed(t *testing.T) {
	m, calls := tapsActionModel(t, []brew.Tap{untrustedTap("a/one"), untrustedTap("b/two")})
	m, _ = pressKeyOn(m, "T")
	if _, ok := m.activeModal.(*modal.MenuModal); !ok {
		t.Fatalf("T opened %T, want the trust menu", m.activeModal)
	}
	m = updateModel(m, landed(m, landedTaps("b/two")))
	wantCursorOn(t, m, "b/two")
	_, cmd := m.handleModalResult(&modal.MenuResult{SelectedIndex: 0}, nil)
	runQueuedTapTask(t, m, cmd)
	wantSingleCall(t, *calls, "trust", "a/one")
}

func TestTrustFormulaFromMenuActsOnTheFormulaTheMenuNamed(t *testing.T) {
	tap := brew.Tap{Name: "a/one", Installed: true, FormulaNames: []string{"a/one/f1", "a/one/f2"}}
	m, calls := tapsActionModel(t, []brew.Tap{tap, untrustedTap("b/two")})
	m, _ = pressKeyOn(m, "T")
	// The tap has formulae and no casks, so "Trust specific formula..." is entry 2.
	m.handleModalResult(&modal.MenuResult{SelectedIndex: 2}, nil)
	if _, ok := m.activeModal.(*modal.MenuModal); !ok {
		t.Fatalf("the formula entry opened %T, want its submenu", m.activeModal)
	}
	m = updateModel(m, landed(m, landedTaps("b/two")))
	wantCursorOn(t, m, "b/two")
	_, cmd := m.handleModalResult(&modal.MenuResult{SelectedIndex: 1}, nil)
	runQueuedTapTask(t, m, cmd)
	wantSingleCall(t, *calls, "trust", "--formula", "a/one/f2")
}

func TestTrustCaskFromMenuActsOnTheCaskTheMenuNamed(t *testing.T) {
	tap := brew.Tap{Name: "a/one", Installed: true, CaskNames: []string{"a/one/c1", "a/one/c2"}}
	m, calls := tapsActionModel(t, []brew.Tap{tap, untrustedTap("b/two")})
	m, _ = pressKeyOn(m, "T")
	// The tap has casks and no formulae, so "Trust specific cask..." is entry 2.
	m.handleModalResult(&modal.MenuResult{SelectedIndex: 2}, nil)
	if _, ok := m.activeModal.(*modal.MenuModal); !ok {
		t.Fatalf("the cask entry opened %T, want its submenu", m.activeModal)
	}
	m = updateModel(m, landed(m, landedTaps("b/two")))
	wantCursorOn(t, m, "b/two")
	_, cmd := m.handleModalResult(&modal.MenuResult{SelectedIndex: 1}, nil)
	runQueuedTapTask(t, m, cmd)
	wantSingleCall(t, *calls, "trust", "--cask", "a/one/c2")
}

// y before the dependency check lands does nothing; the check then lands and
// y uninstalls the package.
func TestUninstallYesWaitsForTheDependencyCheck(t *testing.T) {
	r := &searchUninstallRunner{installed: map[string]bool{"foo": true}}
	m := formulaeModel(r, "foo")
	m, check := pressKeyOn(m, "x")
	if check == nil {
		t.Fatal("x started no dependency check")
	}

	m, cmd := pressKeyOn(m, "y")
	if cmd != nil {
		if _, started := cmd().(TaskStartedMsg); started {
			t.Fatal("y before the check lands started an uninstall")
		}
	}
	if !noTaskQueued(m) {
		t.Fatal("y before the check lands queued an uninstall")
	}
	if cm, ok := m.activeModal.(*modal.ConfirmModal); !ok || !cm.Pending() {
		t.Fatalf("y ended the dialog before the check landed: %T", m.activeModal)
	}
	if got := r.writesSeen(); len(got) != 0 {
		t.Fatalf("writes before the check landed: %v", got)
	}

	m = updateModel(m, check())
	m, cmd = pressKeyOn(m, "y")
	runQueuedTapTask(t, m, cmd)
	wantWrites(t, r, "uninstall foo")
}

// esc on a pending dialog closes it, and a check that lands later opens nothing.
func TestUninstallCheckLandingAfterEscOpensNothing(t *testing.T) {
	r := &searchUninstallRunner{installed: map[string]bool{"foo": true}}
	m := formulaeModel(r, "foo")
	m, check := pressKeyOn(m, "x")
	m = updateModel(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	m = updateModel(m, check())
	if m.activeModal != nil {
		t.Fatalf("a check landing after esc opened %T", m.activeModal)
	}
	if got := r.writesSeen(); len(got) != 0 {
		t.Fatalf("writes = %v, want none", got)
	}
}

// A check that lands after its dialog was answered, and a newer dialog is open,
// resolves nothing: the newer dialog stays pending on its own check.
func TestUninstallCheckForAnEarlierDialogLeavesTheNewerOne(t *testing.T) {
	r := &searchUninstallRunner{installed: map[string]bool{"foo": true, "bar": true}}
	m := formulaeModel(r, "foo", "bar")
	m, checkFoo := pressKeyOn(m, "x")
	m = updateModel(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	m = sendKey(m, "j")
	m, _ = pressKeyOn(m, "x")

	m = updateModel(m, checkFoo())
	cm := confirmOf(t, m)
	if !cm.Pending() {
		t.Fatal("foo's check resolved bar's dialog")
	}
	if want := "Checking what depends on bar…"; cm.Detail() != want {
		t.Fatalf("detail = %q, want %q", cm.Detail(), want)
	}
}

// A failed check says brew's reason, the line of stderr brew gave.
func TestDepCheckFailureGivesBrewsReason(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		return nil, &brew.BrewExitError{Command: "uses", ExitCode: 1, Stderr: "Error: Failed to read formula\n"}
	}
	m := uninstallModel(brew.NewClient(r))
	nm, cmd := m.confirmUninstall(mutUninstall)
	msg := cmd()
	dMsg, ok := msg.(DepCheckMsg)
	if !ok {
		t.Fatalf("expected DepCheckMsg, got %T", msg)
	}
	want := "Dependency check failed: Failed to read formula — other packages may depend on ripgrep."
	if !strings.Contains(dMsg.Message, want) {
		t.Fatalf("message does not give brew's reason, want %q:\n%s", want, dMsg.Message)
	}
	cm := confirmOf(t, updateModel(asModel(nm), dMsg))
	if cm.Detail() != "removes ripgrep; dependents unknown (check failed)" {
		t.Fatalf("detail = %q", cm.Detail())
	}
}

// Fetch passes the flag of the target's kind before the name.
func TestFetchPassesTheKindOfItsTarget(t *testing.T) {
	cases := []struct {
		name   string
		isCask bool
		want   string
	}{
		{"wget", false, "fetch --formula wget"},
		{"firefox", true, "fetch --cask firefox"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got [][]string
			r := brewtest.NewMockRunner()
			r.ExecuteStreamFn = func(ctx context.Context, args ...string) (<-chan string, <-chan error) {
				got = append(got, args)
				ch := make(chan string)
				close(ch)
				errCh := make(chan error, 1)
				close(errCh)
				return ch, errCh
			}
			m := New(brew.NewClient(r), testConfig())
			nm, cmd := m.doMutation(mutTarget{mutType: mutFetch, label: "Fetch", name: tc.name, writeName: tc.name, isCask: tc.isCask})
			runQueuedTapTask(t, asModel(nm), cmd)
			if len(got) != 1 || strings.Join(got[0], " ") != tc.want {
				t.Fatalf("brew calls = %v, want [%s]", got, tc.want)
			}
		})
	}
}

// The check asks about a tap formula by its full name: the short name could be a
// homebrew/core formula.
func TestDepCheckAsksByTheFullNameOfATapFormula(t *testing.T) {
	var got [][]string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		got = append(got, args)
		return nil, nil
	}
	m := uninstallModel(brew.NewClient(r))
	m.panels[PanelFormulae].formulae[0].FullName = "a/one/ripgrep"
	_, cmd := m.confirmUninstall(mutUninstall)
	cmd()
	wantSingleCall(t, got, "uses", "--installed", "a/one/ripgrep")
}
