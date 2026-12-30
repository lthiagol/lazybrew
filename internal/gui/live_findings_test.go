package gui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/gui/style"
)

// dumped runs the Brewfile dump with a brew that writes its file with write and
// answers err, and returns the lines and the error the task gives.
func dumped(t *testing.T, write func(), err error) (string, error) {
	t.Helper()
	ch, errCh := make(chan string, 1), make(chan error, 1)
	write()
	ch <- "a line of brew"
	close(ch)
	errCh <- err
	out, outErr := withSavedPath(context.Background(), ch, errCh, time.Now())
	var lines []string
	for line := range out {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), <-outErr
}

// TestBrewfileDumpSaysWhereTheFileIs: a dump names the file it wrote, in the folder
// lazybrew runs in or where HOMEBREW_BUNDLE_FILE says, and names none it did not write.
func TestBrewfileDumpSaysWhereTheFileIs(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOMEBREW_BUNDLE_FILE", "")
	file := filepath.Join(dir, "Brewfile")
	save := func(path string) func() {
		return func() {
			if err := os.WriteFile(path, []byte("brew \"jq\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	if got, _ := dumped(t, func() {}, nil); got != "a line of brew" {
		t.Errorf("no file was written, but the dump says %q", got)
	}
	if got, err := dumped(t, save(file), nil); got != "a line of brew\nBrewfile saved to "+file || err != nil {
		t.Errorf("the dump says %q, %v", got, err)
	}
	boom := errors.New("boom")
	if got, err := dumped(t, func() {}, boom); strings.Contains(got, "saved") || !errors.Is(err, boom) {
		t.Errorf("a failed dump says %q, %v", got, err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	if got, _ := dumped(t, func() {}, nil); strings.Contains(got, "saved") {
		t.Errorf("a file from before the dump is named: %q", got)
	}
	other := filepath.Join(dir, "mine")
	t.Setenv("HOMEBREW_BUNDLE_FILE", other)
	if got, _ := dumped(t, save(other), nil); !strings.HasSuffix(got, "saved to "+other) {
		t.Errorf("with HOMEBREW_BUNDLE_FILE the dump says %q", got)
	}
}

// TestBrewfileDumpToastNamesTheFile: the whole run, from the menu's choice to the
// toast, which outlives the view that closes itself.
func TestBrewfileDumpToastNamesTheFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOMEBREW_BUNDLE_FILE", "")
	runner := brewtest.NewMockRunner()
	runner.ExecuteStreamFn = func(_ context.Context, args ...string) (<-chan string, <-chan error) {
		if strings.Join(args, " ") != "bundle dump" {
			t.Errorf("ran brew %v", args)
		}
		_ = os.WriteFile("Brewfile", nil, 0o600)
		ch, errCh := make(chan string), make(chan error)
		close(ch)
		close(errCh)
		return ch, errCh
	}
	m := newTestModel()
	m.client = brew.NewClient(runner)
	msgs := drainCmds(m.executeBrewfileAction(0))
	for i := 0; i < 20 && len(msgs) > 0 && lastToastText(m) == ""; i++ {
		next, cmd := m.Update(msgs[0])
		m = asModel(next)
		msgs = append(msgs[1:], drainCmds(cmd)...)
	}
	if got := lastToastText(m); got != "Brewfile saved to "+filepath.Join(dir, "Brewfile") {
		t.Errorf("toast %q", got)
	}
}

// TestLongErrorIsNotCut: an error the status row cannot hold is shown whole under it,
// unless brew's output below already says it.
func TestLongErrorIsNotCut(t *testing.T) {
	const check = "brew bundle can't satisfy your Brewfile's dependencies.\nSatisfy missing dependencies with `brew bundle install`."
	m := newTestModel()
	m.icons = style.UnicodeIcons
	m.opState = &Operation{Title: "Brewfile check", Status: opError, Err: errors.New("brew bundle check: " + check), Started: time.Now(), Ended: time.Now()}
	view := func() string { return ansi.Strip(m.renderOperation(60, 12)) }

	out := view()
	if row := statusRow(t, m, 60); row != "✗ Failed · Esc to close · y copy" {
		t.Errorf("status row %q", row)
	}
	if words := strings.Join(strings.Fields(out), " "); !strings.Contains(words, strings.ReplaceAll(check, "\n", " ")) || strings.Contains(out, "…") {
		t.Errorf("the error is not whole:\n%s", out)
	}

	m.opState.Lines = strings.Split(check, "\n")
	if out = view(); strings.Count(out, "can't satisfy") != 1 {
		t.Errorf("the error should show once:\n%s", out)
	}
	// Cut, scrolled out of the room, inside a step, or followed by more output, the
	// error is not on screen below, so it shows whole.
	whole := strings.ReplaceAll(check, "\n", " ")
	hidden := map[string]struct {
		width, height int
		lines         []string
	}{
		"cut":          {48, 12, strings.Split(check, "\n")},
		"no room":      {60, 4, strings.Split(check, "\n")},
		"in a step":    {60, 20, append([]string{"==> Checking"}, append(strings.Split(check, "\n"), "a", "b")...)},
		"end of step":  {60, 20, append([]string{"==> Checking"}, strings.Split(check, "\n")...)},
		"more output":  {60, 12, append(strings.Split(check, "\n"), "Done.")},
		"a line alike": {60, 12, []string{"`brew bundle install`."}},
	}
	for name, c := range hidden {
		op := operationFrom(Operation{Title: "Brewfile check", Status: opError, Err: m.opState.Err, Started: time.Now(), Ended: time.Now()}, c.lines)
		if got := strings.Join(m.operationErrorLines(op, c.width, c.height-3), " "); strings.Join(strings.Fields(ansi.Strip(got)), " ") != "brew bundle check: "+whole {
			t.Errorf("%s: the error shown is %q", name, got)
		}
	}
	if outputShowsError(&Operation{Lines: []string{"a tap"}}, "brew untap: this is not a tap", 60, 10) {
		t.Error("a line that ends like the error is taken for the error")
	}
	if text := m.copyText(); !strings.Contains(text, "Failed: brew bundle check: brew bundle can't") {
		t.Errorf("a copy lost the error:\n%s", text)
	}
}
