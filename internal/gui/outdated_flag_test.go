package gui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/gui/style"
)

// TestStatusDashboardOutdatedFailureIsUnknown: a failed `brew outdated` is not a
// zero count. The count stays unknown, and the failed read leaves nothing cached,
// so a later load runs brew again.
func TestStatusDashboardOutdatedFailureIsUnknown(t *testing.T) {
	var outdatedCalls int32
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		switch {
		case len(args) >= 1 && args[0] == "outdated":
			atomic.AddInt32(&outdatedCalls, 1)
			return nil, &brew.BrewExitError{Command: "outdated", ExitCode: 1}
		case len(args) >= 1 && args[0] == "services":
			return []byte(`[]`), nil
		case len(args) >= 2 && args[0] == "info":
			return []byte(`{"formulae":[],"casks":[]}`), nil
		case len(args) >= 1 && args[0] == "tap-info":
			return []byte(`{"taps":[]}`), nil
		case len(args) >= 1 && args[0] == "config":
			return []byte(""), nil
		}
		return []byte{}, nil
	}
	client := brew.NewClient(r)

	msg := fetchStatusData(client, true)()
	dMsg, ok := msg.(DataLoadedMsg)
	if !ok {
		t.Fatalf("expected DataLoadedMsg, got %T", msg)
	}
	if joined := dashboardCards(dMsg); !strings.Contains(joined, "not loaded") {
		t.Errorf("a failed outdated read must render as not loaded, got:\n%s", joined)
	}

	msg = fetchStatusData(client, true)()
	if _, ok := msg.(DataLoadedMsg); !ok {
		t.Fatalf("expected DataLoadedMsg, got %T", msg)
	}
	// Each explicit load runs brew outdated once for both classes, or twice when its
	// two reads do not overlap: a failed read is not shared once it has ended. A
	// cached failure would leave the second load without a call, so the count is at least 2.
	if got := atomic.LoadInt32(&outdatedCalls); got < 2 || got > 4 {
		t.Errorf("brew outdated ran %d times, want 2 to 4 (two loads, one or two calls each): the failure must not be cached", got)
	}
}

// TestOutdatedFlagDrawsFormulaeAndCaskRows: brew's outdated flag on the installed
// list draws the outdated badge on the row, with the installed version and the
// version it changes to.
func TestOutdatedFlagDrawsFormulaeAndCaskRows(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		// One `info --installed` call answers both kinds.
		if len(args) >= 2 && args[0] == "info" {
			return []byte(`{"formulae":[{"name":"openssl@3","full_name":"openssl@3","tap":"homebrew/core","versions":{"stable":"2","head":null},"revision":1,"outdated":true,"installed":[{"version":"1","installed_on_request":true,"installed_as_dependency":false,"time":1700000000,"runtime_dependencies":[]}],"dependencies":[],"build_dependencies":[],"bottle":{"stable":{"files":{}}},"pinned":false}],"casks":[{"token":"firefox","full_token":"firefox","name":["Firefox"],"tap":"homebrew/cask","version":"135.0","outdated":true,"installed":"134.0","artifacts":[],"depends_on":{}}]}`), nil
		}
		return []byte{}, nil
	}
	client := brew.NewClient(r)
	ctx := context.Background()

	formulae, err := client.Formulae.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fp := &panelData{id: PanelFormulae, formulae: formulae, items: []string{"openssl@3  1"}}
	formulaRow := plainLine(fp.sidebarRow(0, 40, nil, style.UnicodeIcons, true))
	if !strings.HasPrefix(formulaRow, "▸ "+style.UnicodeIcons.Upgradable+" openssl@3") {
		t.Errorf("formula row should carry the outdated glyph: %q", formulaRow)
	}
	if !strings.Contains(formulaRow, "1 → 2_1") {
		t.Errorf("formula row should show installed → new version: %q", formulaRow)
	}

	casks, err := client.Casks.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cp := &panelData{id: PanelCasks, casks: casks, items: []string{"firefox  134.0"}}
	caskRow := plainLine(cp.sidebarRow(0, 40, nil, style.UnicodeIcons, true))
	if !strings.HasPrefix(caskRow, "▸ "+style.UnicodeIcons.Upgradable+" firefox") {
		t.Errorf("cask row should carry the outdated glyph: %q", caskRow)
	}
	if !strings.Contains(caskRow, "134.0 → 135.0") {
		t.Errorf("cask row should show installed → new version: %q", caskRow)
	}
}
