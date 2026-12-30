package flows_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"lazybrew/internal/gui/testutil"
)

// footerRowsAt140 quits the flow and returns the final frame at 140 columns, with
// its escape codes stripped: the row of the main box's bottom edge that holds
// the keys (the row with the keys' first key), and the bottom bar, the last row.
func footerRowsAt140(t *testing.T, tm *teatest.TestModel, firstKey string) (box, bar string) {
	t.Helper()
	tm.Send(tea.KeyPressMsg{Code: 'q', Text: "q"})
	tm.WaitFinished(t, teatest.WithFinalTimeout(2*time.Second))
	view := ansi.Strip(tm.FinalModel(t).View().Content)
	rows := strings.Split(view, "\n")
	for _, row := range rows {
		if strings.Contains(row, firstKey) {
			box = row
		}
	}
	return box, strings.TrimRight(rows[len(rows)-1], " ")
}

// TestFooterFlowStatusAt140 (lb29 AC-03, r2 F-r1-04): Status at 140 columns shows
// its own keys in the main box's bottom edge, and the global keys centred in the
// bar, with / search and R refresh once.
func TestFooterFlowStatusAt140(t *testing.T) {
	tm := testutil.NewTestModel(t, teatest.WithInitialTermSize(140, 40))
	box, bar := footerRowsAt140(t, tm, "c cleanup")
	if !strings.Contains(box, "c cleanup · d doctor · A autoremove · B brewfile · v vulns · m missing · Enter open … ─╯") {
		t.Errorf("Status box edge at 140 columns = %q, want six Status keys and Enter open, then …", box)
	}
	if want := "←↑↓→ navigate · tab next · 1-7 jump · / search · R refresh · C log · ? help · q quit"; !strings.Contains(bar, want) {
		t.Errorf("Status bar at 140 columns = %q, want it to contain %q", bar, want)
	}
}

// TestFooterFlowFormulaeAt140 (lb29 AC-03): Formulae at 140 columns shows its own
// actions in the box's bottom edge, and the global keys in the bar with / filter
// where / search is. The mock holds no formula, so the edge holds only the keys
// that need no row.
func TestFooterFlowFormulaeAt140(t *testing.T) {
	tm := testutil.NewTestModel(t, teatest.WithInitialTermSize(140, 40))
	tm.Send(tea.KeyPressMsg{Code: '2', Text: "2"})
	box, bar := footerRowsAt140(t, tm, "U upgrade all")
	if !strings.Contains(box, " U upgrade all · L leaves · y copy") {
		t.Errorf("Formulae box edge at 140 columns = %q, want its keys with no row", box)
	}
	if want := "←↑↓→ navigate · tab next · 1-7 jump · / filter · R refresh · C log · ? help · q quit"; !strings.Contains(bar, want) {
		t.Errorf("Formulae bar at 140 columns = %q, want it to contain %q", bar, want)
	}
}
