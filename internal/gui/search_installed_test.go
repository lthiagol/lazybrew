package gui

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/gui/style"
)

// searchRunner answers the two typed search reads with the headerless rows
// brew prints without a TTY, and the installed lists with installedJSON. A nil
// installedErr is a readable list; otherwise the installed reads fail with it.
func searchRunner(installedErr error) *brewtest.MockRunner {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 2 && args[0] == "search" {
			if args[1] == "--formula" {
				return []byte("claude-code-router\nclaude-code-templates\n"), nil
			}
			return []byte("claude-code\nclaude-code@latest\n"), nil
		}
		return []byte{}, nil
	}
	r.ExecuteJSONFn = func(ctx context.Context, result any, args ...string) error {
		if installedErr != nil {
			return installedErr
		}
		// One `info --installed` call reads both lists.
		return jsonInto(result, `{"formulae": [], "casks": [{"token": "claude-code", "name": ["Claude Code"]}]}`)
	}
	return r
}

// searchDone runs the search for query on a model over r and returns the msg.
func searchDone(t *testing.T, r *brewtest.MockRunner, query string) SearchDoneMsg {
	t.Helper()
	m := newTestModel()
	m.client = brew.NewClient(r)
	msg := awaitMsg(t, m.executeSearch(query), 5*time.Second)
	done, ok := msg.(SearchDoneMsg)
	if !ok {
		t.Fatalf("expected SearchDoneMsg, got %T", msg)
	}
	return done
}

// TestSearchRowsCarryTypeAndInstalledState (lb19 AC-02, lb25 AC-02): each row
// names its type and installed state in its result, and its cells draw them:
// the mark for an installed row, the type word, and no row says unknown.
func TestSearchRowsCarryTypeAndInstalledState(t *testing.T) {
	done := searchDone(t, searchRunner(nil), "claude-code")
	if done.Err != nil {
		t.Fatal(done.Err)
	}
	want := map[string]struct {
		typ       string
		installed bool
	}{
		"claude-code-router":    {"formula", false},
		"claude-code-templates": {"formula", false},
		"claude-code":           {"cask", true},
		"claude-code@latest":    {"cask", false},
	}
	if len(done.Raw) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(done.Raw), len(want), done.Raw)
	}
	for i, r := range done.Raw {
		if done.Results[i] != r.Name {
			t.Errorf("item %d is %q, want the row's name %q", i, done.Results[i], r.Name)
		}
		w := want[r.Name]
		cells := searchCells(r, style.UnicodeIcons)
		if cells.right != w.typ {
			t.Errorf("row %q type = %q, want %q", r.Name, cells.right, w.typ)
		}
		if marked := cells.icon == style.UnicodeIcons.Installed; marked != w.installed {
			t.Errorf("row %q installed mark = %v, want %v", r.Name, marked, w.installed)
		}
	}
}

// TestSearchInstalledListUnreadableKeepsTypes (lb19 AC-02 point 3): with the
// installed lists unreadable, the rows keep their type, carry no installed
// mark, and the search does not fail.
func TestSearchInstalledListUnreadableKeepsTypes(t *testing.T) {
	done := searchDone(t, searchRunner(brewtest.ErrTest), "claude-code")
	if done.Err != nil {
		t.Fatalf("search failed on an unreadable installed list: %v", done.Err)
	}
	for _, r := range done.Raw {
		if r.Installed {
			t.Errorf("row %q marked installed with no installed list", r.Name)
		}
	}
	if done.Raw[0].IsFormula != true || done.Raw[2].IsCask != true {
		t.Errorf("types lost with the installed list unread: %+v", done.Raw)
	}
}

// TestRemarkKeepsMarksOfUnreadableList (lb19 AC-02, F-r1-04): a re-mark whose
// installed lists cannot be read leaves the marks as they were, so the rows
// still installed stay installed. Both kinds come from one brew call, so one
// failure reads both. When the call succeeds, the rows are re-marked from it.
func TestRemarkKeepsMarksOfUnreadableList(t *testing.T) {
	cases := []struct {
		name                         string
		fail                         bool
		jqInstalled, claudeInstalled bool
	}{
		{name: "unreadable", fail: true, jqInstalled: true, claudeInstalled: true},
		{name: "readable", fail: false, jqInstalled: false, claudeInstalled: true},
	}
	for _, tc := range cases {
		mr := brewtest.NewMockRunner()
		mr.ExecuteJSONFn = func(ctx context.Context, result any, args ...string) error {
			if tc.fail {
				return brewtest.ErrTest
			}
			return jsonInto(result, `{"formulae": [], "casks": [{"token": "claude-code", "name": ["Claude Code"]}]}`)
		}
		rows := []brew.SearchResult{
			{Name: "jq", IsFormula: true, Installed: true},
			{Name: "claude-code", IsCask: true, Installed: true},
		}
		m := searchRowsModel(&searchUninstallRunner{}, rows)
		m.client = brew.NewClient(mr)

		m = updateModel(m, m.remarkSearch()())

		if got := m.searchResults[0].Installed; got != tc.jqInstalled {
			t.Errorf("%s: jq Installed = %v, want %v", tc.name, got, tc.jqInstalled)
		}
		if got := m.searchResults[1].Installed; got != tc.claudeInstalled {
			t.Errorf("%s: claude-code Installed = %v, want %v", tc.name, got, tc.claudeInstalled)
		}
	}
}

// jsonInto decodes the JSON text into result, as the runner would.
func jsonInto(result any, text string) error {
	return json.Unmarshal([]byte(text), result)
}
