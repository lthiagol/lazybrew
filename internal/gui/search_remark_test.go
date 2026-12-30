package gui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"lazybrew/internal/brew"
)

// TestSlowRemarkCannotRestoreAStaleMark (LB-20 b): two uninstalls finish back to
// back, so two re-marks are issued. The first read the cask list before the
// second uninstall and is delivered last. It must not restore the mark the
// second re-mark cleared.
func TestSlowRemarkCannotRestoreAStaleMark(t *testing.T) {
	r := searchRunner(nil)
	cask := true
	readJSON := r.ExecuteJSONFn
	r.ExecuteJSONFn = func(ctx context.Context, result any, args ...string) error {
		if !cask {
			return jsonInto(result, `{"casks": []}`)
		}
		return readJSON(ctx, result, args...)
	}
	m := newTestModel()
	m.client = brew.NewClient(r)
	m.activePanel = PanelSearch
	rows := []brew.SearchResult{{Name: "claude-code", IsCask: true, Installed: true}}
	m = updateModel(m, landed(m, SearchDoneMsg{Results: searchItems(rows), Raw: rows}))

	slow := m.remarkSearch()
	slowMsg := slow()
	// The second uninstall invalidates the cask list it reads, as a write does,
	// and its end counts the re-mark.
	cask = false
	m.client.Cache.InvalidateFor("uninstall")
	m.writeEnded("uninstall:claude-code")
	fastMsg := m.remarkSearch()()

	m = updateModel(m, fastMsg)
	m = updateModel(m, slowMsg)

	if m.searchResults[0].Installed {
		t.Error("a slow re-mark from before the second uninstall restored the installed mark")
	}
	if item := m.panels[PanelSearch].items[0]; strings.Contains(item, "installed") {
		t.Errorf("the row's item shows installed after a stale re-mark: %q", item)
	}
}

// TestRemarkOvertakenByAFailedWriteReadsAgain: a trust write that fails counts a
// re-mark and starts none, so the marks still being read are read again rather
// than lost.
func TestRemarkOvertakenByAFailedWriteReadsAgain(t *testing.T) {
	r := searchRunner(nil)
	r.ExecuteJSONFn = func(_ context.Context, result any, _ ...string) error {
		return jsonInto(result, `{"formulae": [], "casks": []}`)
	}
	m := newTestModel()
	m.client = brew.NewClient(r)
	m.activePanel = PanelSearch
	rows := []brew.SearchResult{{Name: "claude-code", IsCask: true, Installed: true}}
	m = updateModel(m, landed(m, SearchDoneMsg{Results: searchItems(rows), Raw: rows}))

	marks := m.remarkSearch()()
	m.writeEnded("trust:user/repo")
	nm, cmd := m.Update(marks)
	m = feedBack(asModel(nm), cmd)
	if m.searchResults[0].Installed {
		t.Error("the uninstalled cask is still marked installed")
	}
}

// TestFullRefreshKeepsTheSearchInfo: R re-marks the rows and leaves the info pane
// alone, also when another panel is active.
func TestFullRefreshKeepsTheSearchInfo(t *testing.T) {
	m := newTestModel()
	m.client = brew.NewClient(searchRunner(nil))
	m.activePanel = PanelTaps
	m.searchResults = []brew.SearchResult{{Name: "jq", IsFormula: true}}
	m.searchInfoErr = errors.New("no such formula")
	m = updateModel(m, RefreshMsg{})
	if !m.hasSearchInfo() {
		t.Error("R emptied the Search info pane")
	}
	m = updateModel(m, RefreshMsg{Task: "upgrade:jq"})
	if m.hasSearchInfo() {
		t.Error("a write kept info that no read can replace")
	}
}
