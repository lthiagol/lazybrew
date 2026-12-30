package gui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/style"
)

// outdatedTab is a model on tab of the Outdated panel, with the panel landed as
// msg says, or not loaded when msg is nil.
func outdatedTab(msg *DataLoadedMsg, tab int) *Model {
	m := newTestModel()
	m.icons = style.UnicodeIcons
	if msg != nil {
		m = updateModel(m, landed(m, *msg))
	}
	m.activePanel, m.activeTab = PanelOutdated, tab
	return m
}

// TestOutdatedEmptyLiveSaysUpToDate: a live read with nothing outdated says so on
// Info and on Versions, in the success style and with the OK icon.
func TestOutdatedEmptyLiveSaysUpToDate(t *testing.T) {
	want := style.SuccessText.Render("✔ Everything is up to date")
	for _, tab := range []int{outdatedInfoTab, outdatedVersionsTab} {
		m := outdatedTab(&DataLoadedMsg{PanelID: PanelOutdated, Items: []string{}}, tab)
		if out := m.renderContent(80, 20); out != want {
			t.Fatalf("tab %d of a live empty Outdated: got %q, want %q", tab, out, want)
		}
	}
}

// TestOutdatedEmptyNotLiveKeepsItsText: an unloaded, failed or saved Outdated
// panel keeps the text it had: "No selection" on Info, "Everything up to date!"
// on Versions, and the error on a failed read.
func TestOutdatedEmptyNotLiveKeepsItsText(t *testing.T) {
	saved := outdatedTab(nil, outdatedInfoTab)
	p := saved.panels[PanelOutdated]
	p.loaded, p.asOf = true, time.Now()

	cases := []struct {
		name string
		m    *Model
		tab  int
		want string
	}{
		{"not loaded info", outdatedTab(nil, outdatedInfoTab), outdatedInfoTab, "No selection"},
		{"not loaded versions", outdatedTab(nil, outdatedVersionsTab), outdatedVersionsTab, "Everything up to date!"},
		{"saved info", saved, outdatedInfoTab, "No selection"},
		{"saved versions", saved, outdatedVersionsTab, "Everything up to date!"},
	}
	for _, c := range cases {
		c.m.activeTab = c.tab
		out := ansi.Strip(c.m.renderContent(80, 20))
		if !strings.Contains(out, c.want) || strings.Contains(out, "Everything is up to date") {
			t.Errorf("%s: want %q and not the up-to-date line, got:\n%s", c.name, c.want, out)
		}
	}

	failed := outdatedTab(&DataLoadedMsg{PanelID: PanelOutdated, Err: errors.New("brew timed out")}, outdatedInfoTab)
	out := ansi.Strip(failed.renderContent(80, 20))
	if !strings.Contains(out, "brew timed out") || strings.Contains(out, "Everything is up to date") {
		t.Fatalf("a failed Outdated read should show its error, not the up-to-date line, got:\n%s", out)
	}
}

// TestOutdatedFooterIsCopyWhenNothingOutdated: with nothing outdated the footer
// offers only the copy key; with a row it keeps the panel's keys.
func TestOutdatedFooterIsCopyWhenNothingOutdated(t *testing.T) {
	empty := outdatedTab(&DataLoadedMsg{PanelID: PanelOutdated, Items: []string{}}, outdatedInfoTab)
	if got := empty.mainHints(); !slices.Equal(got, []keyHint{keyCopy}) {
		t.Fatalf("the footer of an empty Outdated = %v, want only the copy key", got)
	}

	row := outdatedTab(&DataLoadedMsg{PanelID: PanelOutdated, Items: []string{"ripgrep"},
		Formulae: []brew.Formula{{Name: "ripgrep", Version: "14.1.1", NewVersion: "14.1.2", Outdated: true}}}, outdatedInfoTab)
	if got := row.mainHints(); !slices.Equal(got, panelHints(PanelOutdated)) {
		t.Fatalf("the footer of an Outdated with a row = %v, want the panel's keys %v", got, panelHints(PanelOutdated))
	}
}
