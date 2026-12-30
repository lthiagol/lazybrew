package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/gui"
)

// runCmds runs cmd and every command a batch holds, as the program would.
func runCmds(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range batch {
			runCmds(c)
		}
	}
}

// TestRunnerLaunchNeverTouchesTheCacheDir: a launch with a runner the caller
// passed keeps no launch snapshot, so a good landing saves nothing to the cache.
func TestRunnerLaunchNeverTouchesTheCacheDir(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	m, err := New(Options{Runner: brewtest.NewMockRunner()})
	if err != nil {
		t.Fatal("New() returned error:", err)
	}
	_, cmd := m.Update(gui.DataLoadedMsg{
		PanelID:  gui.PanelFormulae,
		Items:    []string{"jq"},
		Formulae: []brew.Formula{{Name: "jq"}},
	})
	runCmds(cmd)
	entries, err := os.ReadDir(cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the cache dir holds %d entries after a runner launch, want none (%s)", len(entries), filepath.Join(cache, "lazybrew"))
	}
}

// TestNextLaunchShowsWhatThisOneRead: a launch saves a good read under the cache
// dir, and the next launch's first frame has its rows.
func TestNextLaunchShowsWhatThisOneRead(t *testing.T) {
	home := t.TempDir()
	// Linux reads XDG_CACHE_HOME, macOS HOME.
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	launch := func(brewPath string) tea.Model {
		t.Helper()
		m, err := New(Options{Runner: brewtest.NewMockRunner()})
		if err != nil {
			t.Fatal("New() returned error:", err)
		}
		useSnapshot(m.(*gui.Model), brewPath)
		m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		return m
	}
	shows := func(m tea.Model) bool { return strings.Contains(m.View().Content, "some-formula") }

	first := launch("/opt/homebrew/bin/brew")
	if shows(first) {
		t.Fatal("the first launch already shows the row")
	}
	_, cmd := first.Update(gui.DataLoadedMsg{
		PanelID:  gui.PanelFormulae,
		Items:    []string{"some-formula"},
		Formulae: []brew.Formula{{Name: "some-formula"}},
	})
	runCmds(cmd)
	if !shows(launch("/opt/homebrew/bin/brew")) {
		t.Error("the next launch does not show what this one read")
	}
	if shows(launch("/usr/local/bin/brew")) {
		t.Error("another Homebrew shows this one's rows")
	}
}

// TestNoCacheDirMeansNoSnapshot: without a cache directory a launch works as it
// does without a snapshot, and writes nothing beside the program.
func TestNoCacheDirMeansNoSnapshot(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Chdir(t.TempDir())
	m, err := New(Options{Runner: brewtest.NewMockRunner(), ConfigPath: "none.yml"})
	if err != nil {
		t.Skipf("no launch without a home: %v", err)
	}
	useSnapshot(m.(*gui.Model), "/opt/homebrew/bin/brew")
	_, cmd := m.Update(gui.DataLoadedMsg{PanelID: gui.PanelFormulae, Items: []string{"jq"}, Formulae: []brew.Formula{{Name: "jq"}}})
	runCmds(cmd)
	if entries, _ := os.ReadDir("."); len(entries) != 0 {
		t.Errorf("the launch wrote %v into the current directory", entries)
	}
}
