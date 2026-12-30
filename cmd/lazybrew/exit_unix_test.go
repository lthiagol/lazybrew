//go:build unix

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"lazybrew/internal/brew"
)

type idleModel struct{}

func (idleModel) Init() tea.Cmd                         { return nil }
func (m idleModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (idleModel) View() tea.View                        { return tea.NewView("") }

// A closed terminal ends the program, and the write still running is
// interrupted: brew gets to clean up.
func TestHangupInterruptsTheRunningWrite(t *testing.T) {
	dir := t.TempDir()
	cleaned := filepath.Join(dir, "cleaned")
	script := filepath.Join(dir, "brew")
	body := fmt.Sprintf("#!/bin/sh\ntrap 'echo done > %s; exit 130' INT\necho ready\nwhile true; do sleep 0.01; done\n", cleaned)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := brew.NewDefaultRunnerWithPath(script)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, errs := r.ExecuteStream(ctx, "upgrade")
	if line := <-out; line != "ready" {
		t.Fatalf("first line = %q", line)
	}

	p := tea.NewProgram(idleModel{}, tea.WithInput(nil), tea.WithOutput(io.Discard))
	started := make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		close(started)
		ended <- runProgram(p)
	}()
	<-started
	p.Send(nil) // returns once the program's loop takes messages
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("the program ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the program did not end on SIGHUP")
	}
	select {
	case <-errs:
	case <-time.After(5 * time.Second):
		t.Fatal("brew ran on after the program ended")
	}
	if _, err := os.Stat(cleaned); err != nil {
		t.Fatalf("brew was not interrupted: %v", err)
	}
}

// A read running when the program quits is killed: brew runs in its own session,
// so nothing else would stop it, and it is gone once the program has returned.
func TestHangupKillsTheRunningRead(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	script := filepath.Join(dir, "brew")
	body := fmt.Sprintf("#!/bin/sh\necho $$ > %s\nsleep 30\n", pidFile)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := brew.NewDefaultRunnerWithPath(script)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { brew.Supervise() })

	p := tea.NewProgram(idleModel{}, tea.WithInput(nil), tea.WithOutput(io.Discard))
	started := make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		close(started)
		ended <- runProgram(p)
	}()
	<-started
	p.Send(nil) // returns once the program's loop takes messages, so brew is supervised
	read := make(chan error, 1)
	go func() {
		_, err := r.Execute(context.Background(), "info")
		read <- err
	}()
	pid := waitForPidFile(t, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("the program ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the program did not end on SIGHUP")
	}
	select {
	case err := <-read:
		if err == nil {
			t.Fatal("the killed read reported no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("brew ran on after the program ended")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("brew pid %d is still there: %v", pid, err)
	}
}

// waitForPidFile polls until path holds a pid and returns it.
func waitForPidFile(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s never held a pid", path)
	return 0
}
