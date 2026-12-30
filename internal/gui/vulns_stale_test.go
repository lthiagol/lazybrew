package gui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
)

const vulnsStaleText = "Scanned before the last change. Press v to scan again."

// doneVulns is the Status panel with a finished check that found nothing.
func doneVulns() *Model {
	m := newTestModel()
	m.vulns = vulnsState{status: vulnsDone, report: brew.VulnReport{Parsed: true, Checked: 3, Complete: true}}
	return m
}

// vulnsFirstLine is the first row of the Vulns tab.
func vulnsFirstLine(m *Model) string {
	return strings.SplitN(ansi.Strip(m.vulnsTabView(100)), "\n", 2)[0]
}

// A package write that ends after a check, with any result, marks the report
// old: it starts with the line that says so, and the key that scans again.
func TestPackageWriteMarksTheVulnsReportOld(t *testing.T) {
	cases := []TaskCompletedMsg{
		{ID: "upgrade:wget", Title: "Upgrade wget"},
		{ID: "uninstall:wget", Title: "Uninstall wget", Err: brewtest.ErrTest},
		{ID: "brewfile-cleanup", Title: "Brewfile cleanup", Err: brewtest.ErrTest},
	}
	for _, msg := range cases {
		m := updateModel(doneVulns(), msg)
		if first := vulnsFirstLine(m); !strings.Contains(first, vulnsStaleText) {
			t.Errorf("%s: first line = %q, want the stale line", msg.ID, first)
		}
	}
}

// Pins, taps, services, the Brewfile dump, check and list, and brew update change no
// package, so the report stays as it is.
func TestOtherTasksLeaveTheVulnsReportAlone(t *testing.T) {
	ids := []string{"pin:wget", "untap:user/tap", "tap-user/tap", "service-stop:moshi-hook", "brewfile-dump", "brewfile-check", "brewfile-list", "brew-update"}
	for _, id := range ids {
		m := updateModel(doneVulns(), TaskCompletedMsg{ID: id, Title: "T"})
		if strings.Contains(vulnsFirstLine(m), vulnsStaleText) || m.vulns.stale {
			t.Errorf("%s marked the vulns report old", id)
		}
	}
}

// A new check clears the line, once its report lands.
func TestNewVulnsCheckClearsTheStaleLine(t *testing.T) {
	m := updateModel(doneVulns(), TaskCompletedMsg{ID: "upgrade:wget", Title: "Upgrade wget"})
	m = sendKey(m, "v")
	if m.vulns.status != vulnsRunning || m.vulns.stale {
		t.Fatalf("a new check should start clear, got status %v stale %v", m.vulns.status, m.vulns.stale)
	}
	m = updateModel(m, VulnsMsg{Report: brew.VulnReport{Parsed: true, Checked: 3, Complete: true}})
	if out := ansi.Strip(m.vulnsTabView(100)); strings.Contains(out, "Scanned before the last change") {
		t.Fatalf("the report of a new check should not say it is old, got:\n%s", out)
	}
}

// A package write that ends while a check runs makes that check's report old: it
// may have been read before the change.
func TestWriteDuringAVulnsCheckMarksItsReportOld(t *testing.T) {
	m := sendKey(newTestModel(), "v")
	m = updateModel(m, TaskCompletedMsg{ID: "upgrade:wget", Title: "Upgrade wget"})
	m = updateModel(m, VulnsMsg{Report: brew.VulnReport{Parsed: true, Checked: 3, Complete: true}})
	if first := vulnsFirstLine(m); !strings.Contains(first, vulnsStaleText) {
		t.Fatalf("first line = %q, want the stale line", first)
	}
}
