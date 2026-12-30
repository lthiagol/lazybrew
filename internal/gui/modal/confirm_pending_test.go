package modal

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func pressConfirm(m *ConfirmModal, key string) {
	switch key {
	case "enter":
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	case "esc":
		m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	default:
		m.Update(tea.KeyPressMsg{Code: []rune(key)[0], Text: key})
	}
}

// While pending, y and enter do nothing: the dialog stays open and answers no.
func TestPendingConfirmIgnoresYesKeys(t *testing.T) {
	for _, key := range []string{"y", "enter"} {
		m := NewConfirmModal(ActionDanger, "Uninstall", "Uninstall bash?").WithPending("Checking…")
		pressConfirm(m, key)
		if m.Done() || m.Result().(*ConfirmResult).Confirmed {
			t.Fatalf("%s on a pending confirm answered it", key)
		}
		if !m.Pending() {
			t.Fatalf("%s on a pending confirm ended the wait", key)
		}
	}
}

// While pending, n and esc still answer, and the arrows still move the cursor.
func TestPendingConfirmStillAcceptsNoEscAndArrows(t *testing.T) {
	m := NewConfirmModal(ActionDanger, "Uninstall", "Uninstall bash?").WithPending("Checking…")
	pressConfirm(m, "h")
	pressConfirm(m, "y")
	pressConfirm(m, "n")
	if !m.Done() || m.Cancelled() || m.Result().(*ConfirmResult).Confirmed {
		t.Fatal("n on a pending confirm should answer no")
	}

	c := NewConfirmModal(ActionDanger, "Uninstall", "Uninstall bash?").WithPending("Checking…")
	pressConfirm(c, "esc")
	if !c.Done() || !c.Cancelled() {
		t.Fatal("esc on a pending confirm should cancel it")
	}
}

// A pending confirm offers no y, since y does nothing until the check lands.
func TestPendingConfirmHintsDoNotOfferYes(t *testing.T) {
	m := NewConfirmModal(ActionDanger, "Uninstall", "Uninstall bash?").WithPending("Checking…")
	for _, h := range m.Hints() {
		if h.Key == "y" {
			t.Fatalf("a pending confirm hints y: %+v", m.Hints())
		}
	}
	if idle := NewConfirmModal(ActionDanger, "Uninstall", "Uninstall bash?").Hints(); idle[0].Key != "y" {
		t.Fatalf("an idle confirm should still offer y first, got %+v", idle)
	}
}

// The pending text is the subtle detail line until Resolve, which replaces the
// question and the detail and lets y confirm. The cursor keeps where the user left it.
func TestResolveReplacesTextAndKeepsTheCursor(t *testing.T) {
	m := NewConfirmModal(ActionDanger, "Uninstall", "Uninstall bash?").WithPending("Checking what depends on bash…")
	if m.Detail() != "Checking what depends on bash…" {
		t.Fatalf("pending detail = %q", m.Detail())
	}

	pressConfirm(m, "h")
	m.Resolve("Uninstall bash?\n\nThe following depend on bash:\n  direnv", "removes bash; 1 package depends on it")
	if m.Pending() {
		t.Fatal("Resolve left the confirm pending")
	}
	if m.Detail() != "removes bash; 1 package depends on it" {
		t.Fatalf("resolved detail = %q", m.Detail())
	}
	pressConfirm(m, "y")
	if !m.Done() || !m.Result().(*ConfirmResult).Confirmed {
		t.Fatal("y after Resolve should confirm")
	}
}

// Resolve leaves the cursor on no unless the user moved it, so enter answers no.
func TestResolveLeavesTheCursorOnNo(t *testing.T) {
	m := NewConfirmModal(ActionDanger, "Uninstall", "Uninstall bash?").WithPending("Checking…")
	m.Resolve("Uninstall bash?", "removes bash")
	pressConfirm(m, "enter")
	if !m.Done() || m.Result().(*ConfirmResult).Confirmed {
		t.Fatal("enter after Resolve with the cursor untouched should answer no")
	}
}

// The key line shows [y]es only once y answers.
func TestPendingConfirmDrawsNoYes(t *testing.T) {
	m := NewConfirmModal(ActionDanger, "Uninstall", "Uninstall bash?").WithPending("Checking…")
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "[y]") || !strings.Contains(view, "[n]") {
		t.Fatalf("a pending confirm should offer only no:\n%s", view)
	}
	m.Resolve("Uninstall bash?", "removes bash")
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "[y]") {
		t.Fatalf("a resolved confirm should offer yes:\n%s", view)
	}
}
