package gui

import (
	"context"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/gui/modal"
)

// beginUpdate marks the update running and queues it. The flag is set before
// the task is queued, so nothing that reads it sees a gap.
func (m *Model) beginUpdate() tea.Cmd {
	m.isUpdating = true
	m.updateOutput = nil
	return m.startBrewUpdate()
}

// startBrewUpdate enqueues `brew update` and starts it. It runs through
// DiagnosticsWrite.Update, so the update's cache group is dropped when it
// finishes. A dropped enqueue resets isUpdating and returns a warning toast.
func (m *Model) startBrewUpdate() tea.Cmd {
	client := m.client
	t := streamTask("brew-update", "brew update", func(ctx context.Context) (<-chan string, <-chan error) {
		return client.DiagnosticsWrite.Update(ctx)
	})
	// A dropped enqueue would leave isUpdating stuck true and block every
	// later R update, so surface the failure and reset the flag (r1 finding 7).
	c, err := m.tryEnqueue(t)
	if err != nil {
		m.isUpdating = false
		// No update will run, so nothing waits for one (updatePending).
		m.updateSettled = true
	}
	return c
}

func (m *Model) executeBrewfileAction(index int) tea.Cmd {
	actions := []string{"dump", "install", "cleanup", "check", "list"}
	if index < 0 || index >= len(actions) {
		return nil
	}
	action := actions[index]
	title := "Brewfile " + action

	client := m.client
	t := streamTask("brewfile-"+action, title, func(ctx context.Context) (<-chan string, <-chan error) {
		return client.Runner.ExecuteStream(ctx, "bundle", action)
	})

	if action == "dump" {
		t = streamTask(brewfileDumpID, title, func(ctx context.Context) (<-chan string, <-chan error) {
			started := time.Now()
			ch, errCh := client.Runner.ExecuteStream(ctx, "bundle", action)
			return withSavedPath(ctx, ch, errCh, started)
		})
	}
	return m.enqueue(t)
}

// brewfileDumpID is the task of brew bundle dump.
const brewfileDumpID = "brewfile-dump"

// brewfileSaved starts the line that says where a dump saved its file.
const brewfileSaved = "Brewfile saved to "

// brewfilePath is the file brew bundle writes: HOMEBREW_BUNDLE_FILE, or Brewfile in
// the folder lazybrew was started from (brew's bundle/brewfile.rb).
func brewfilePath() (string, error) {
	name := os.Getenv("HOMEBREW_BUNDLE_FILE")
	if name == "" {
		name = "Brewfile"
	}
	return filepath.Abs(name)
}

// withSavedPath passes on a dump's output and error, and after a success adds the
// line that says where the file is: brew prints nothing. It says so only of a file
// written since started, as brew's own settings files can name another one.
func withSavedPath(ctx context.Context, in <-chan string, inErr <-chan error, started time.Time) (<-chan string, <-chan error) {
	out, outErr := make(chan string, 1), make(chan error, 1)
	go func() {
		defer close(outErr)
		defer close(out)
		send := func(line string) {
			select {
			case out <- line:
			case <-ctx.Done():
			}
		}
		for line := range in {
			send(line)
		}
		err := <-inErr
		if err == nil {
			if path, perr := brewfilePath(); perr == nil {
				// A file's time can be a clock tick older than started.
				if info, serr := os.Stat(path); serr == nil && info.ModTime().After(started.Add(-time.Second)) {
					send(brewfileSaved + path)
				}
			}
		}
		outErr <- err
	}()
	return out, outErr
}

func (m Model) brewfileMenu() (tea.Model, tea.Cmd) {
	menuItems := []string{
		"Export to Brewfile (brew bundle dump)",
		"Install from Brewfile (brew bundle install)",
		"Cleanup (brew bundle cleanup)",
		"Check (brew bundle check)",
		"List entries (brew bundle list)",
	}
	menuModal := modal.NewMenuModal("Brewfile", menuItems)
	m.pendingAction = "brewfile"
	m.activeModal = menuModal
	return m, menuModal.Init()
}

// startDoctor starts a brew doctor run as the newest one: a landing applies only
// when it carries this generation (landDoctor).
func (m *Model) startDoctor() tea.Cmd {
	m.doctorForced = false
	m.doctorGen++
	m.doctorPending = true
	return fetchDoctor(m.client, m.doctorGen)
}

// launchDoctor starts the launch's brew doctor run when no update is running to
// start it: a fresh brew (auto), or an update that was refused, which ends with no
// refresh. A running update starts it at its end instead. It does nothing when a
// run has started already (d, R), and does not ask which panel is shown: the
// Health card waits for this run even when the user has moved on.
func (m *Model) launchDoctor() tea.Cmd {
	if m.doctorGen != 0 || m.isUpdating || m.quitting {
		return nil
	}
	return m.startDoctor()
}

// openDoctorTab opens the Doctor tab and runs brew doctor again, so the tab shows
// what brew says now: the diagnostics cache is dropped first, as R drops it. A
// run that already started that way is the answer, so d again starts no second.
func (m Model) openDoctorTab() (tea.Model, tea.Cmd) {
	m.activeTab = statusDoctorTab
	if m.doctorPending && m.doctorForced {
		return m, nil
	}
	m.invalidateCacheGroup("diagnostics")
	cmd := m.startDoctor()
	m.doctorForced = true
	return m, cmd
}

// openDiagnosticsTab switches the Status panel to the Missing tab and loads it
// afresh. The diagnostics cache is dropped first, as R drops it, so the tab
// shows what brew says now.
func (m Model) openDiagnosticsTab(tab int) (tea.Model, tea.Cmd) {
	m.activeTab = tab
	m.invalidateCacheGroup("diagnostics")
	delete(m.tabContent, tabKey(PanelStatus, tab, statusItemName))
	cmd := m.loadTabContent()
	return m, cmd
}

// executeCleanup runs brew cleanup through the task manager, after its confirm.
func (m Model) executeCleanup() (tea.Model, tea.Cmd) {
	client := m.client
	t := streamTask("cleanup", "Cleanup", func(ctx context.Context) (<-chan string, <-chan error) {
		return client.DiagnosticsWrite.Cleanup(ctx)
	})

	c := m.enqueue(t)
	return m, c
}

// executeAutoremove runs brew autoremove through the task manager, after its confirm.
func (m Model) executeAutoremove() (tea.Model, tea.Cmd) {
	client := m.client
	t := streamTask("autoremove", "Autoremove", func(ctx context.Context) (<-chan string, <-chan error) {
		return client.DiagnosticsWrite.Autoremove(ctx)
	})

	c := m.enqueue(t)
	return m, c
}
