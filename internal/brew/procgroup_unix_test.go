//go:build unix

package brew

// Tests for cancel killing brew's whole process group: a child brew started
// must not keep the stream open, and must be gone once the cancel is done.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// writeGrandchildBrew is a fake brew that starts a background child holding
// its stdout and stderr, records the child's pid in pidFile, then waits.
func writeGrandchildBrew(t *testing.T) (*DefaultRunner, string) {
	t.Helper()
	pidFile := filepath.Join(t.TempDir(), "pid")
	r := writeFakeBrew(t, fmt.Sprintf("sleep 30 &\necho $! > %s\nwait\n", pidFile))
	return r, pidFile
}

// waitForPid polls until pidFile holds a pid and returns it.
func waitForPid(t *testing.T, pidFile string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 0 {
				t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
				return pid
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("fake brew never recorded its child pid")
	return 0
}

// shortenKillGroupDelay runs the test with a WaitDelay of d, so a stray holder
// is cut off in d rather than killGroupDelay.
func shortenKillGroupDelay(t *testing.T, d time.Duration) {
	t.Helper()
	orig := killGroupDelay
	killGroupDelay = d
	t.Cleanup(func() { killGroupDelay = orig })
}

func shortenInterruptGrace(t *testing.T, d time.Duration) {
	t.Helper()
	orig := interruptGrace
	interruptGrace = d
	t.Cleanup(func() { interruptGrace = orig })
}

// waitGone polls until the process no longer exists.
func waitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("child pid %d still alive after cancel", pid)
}

// TestExecuteStreamCancelKillsGrandchild locks AC-01: cancelling a stream
// kills brew's children too, so the stream closes and reports the cancel
// without waiting for the child's sleep.
func TestExecuteStreamCancelKillsGrandchild(t *testing.T) {
	shortenInterruptGrace(t, 200*time.Millisecond)
	r, pidFile := writeGrandchildBrew(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, errCh := r.ExecuteStream(ctx, "whatever")

	pid := waitForPid(t, pidFile)
	cancel()

	drained := make(chan struct{})
	go func() {
		for range out {
		}
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Fatal("ExecuteStream did not close after cancel: a child kept the pipe open")
	}

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled after cancel, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ExecuteStream did not report the cancel in time")
	}
	waitGone(t, pid)
}

// TestExecuteCancelKillsGrandchild locks AC-01 for Execute: a cancel returns
// promptly and leaves no child running.
func TestExecuteCancelKillsGrandchild(t *testing.T) {
	r, pidFile := writeGrandchildBrew(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := r.Execute(ctx, "whatever")
		done <- err
	}()

	pid := waitForPid(t, pidFile)
	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error after cancel, got nil")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Execute did not return after cancel: a child kept the pipe open")
	}
	waitGone(t, pid)
}

// TestExecuteStreamStrayHolderDoesNotHang locks the WaitDelay half of AC-01: a
// child that leaves the process group (setsid) keeps the pipes open and
// escapes the group kill, yet the cancelled stream still closes once
// killGroupDelay has passed.
func TestExecuteStreamStrayHolderDoesNotHang(t *testing.T) {
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid not available")
	}
	shortenKillGroupDelay(t, 100*time.Millisecond)
	shortenInterruptGrace(t, 200*time.Millisecond)
	pidFile := filepath.Join(t.TempDir(), "pid")
	r := writeFakeBrew(t, fmt.Sprintf("setsid sleep 30 &\necho $! > %s\nwait\n", pidFile))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, errCh := r.ExecuteStream(ctx, "whatever")
	waitForPid(t, pidFile)
	cancel()

	drained := make(chan struct{})
	go func() {
		for range out {
		}
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Fatal("ExecuteStream hung on a stray pipe holder")
	}

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled after cancel, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ExecuteStream did not report the cancel in time")
	}
}

// TestExecuteStrayHolderAfterExitIsNotAFailure locks finishErr: brew exits 0
// while a setsid child still holds stdout, so Wait returns ErrWaitDelay once
// killGroupDelay has passed. The command succeeded, so Execute reports no error and keeps
// its output.
func TestExecuteStrayHolderAfterExitIsNotAFailure(t *testing.T) {
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid not available")
	}
	shortenKillGroupDelay(t, 100*time.Millisecond)
	pidFile := filepath.Join(t.TempDir(), "pid")
	r := writeFakeBrew(t, fmt.Sprintf("setsid sleep 30 &\necho $! > %s\necho done\nexit 0\n", pidFile))

	out, err := r.Execute(context.Background(), "whatever")
	waitForPid(t, pidFile)
	if err != nil {
		t.Fatalf("expected no error for a successful brew, got %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "done" {
		t.Fatalf("expected output %q, got %q", "done", got)
	}
}

// cancelStream starts script as brew, cancels it once it has printed "ready",
// and returns the stream's error and how long the stop took. Nothing reads the
// output after the cancel, as in the task manager.
func cancelStream(t *testing.T, script string) (error, time.Duration) {
	t.Helper()
	r := writeFakeBrew(t, script)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, errCh := r.ExecuteStream(ctx, "whatever")
	if line := <-out; line != "ready" {
		t.Fatalf("first line = %q, want ready", line)
	}
	start := time.Now()
	cancel()
	select {
	case err := <-errCh:
		return err, time.Since(start)
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end after the cancel")
		return nil, 0
	}
}

// A cancelled write is interrupted, not killed: brew finishes its cleanup, and
// the lines it prints meanwhile do not break it. More lines than the stream
// buffers, each to a pipe that must still be open.
func TestExecuteStreamCancelLetsBrewCleanUp(t *testing.T) {
	cleaned := filepath.Join(t.TempDir(), "cleaned")
	script := fmt.Sprintf(`set -e
cleanup() {
	i=0
	while [ $i -lt 3000 ]; do echo "cleaning up $i"; i=$((i+1)); done
	echo done > %s
	exit 130
}
trap cleanup INT
echo ready
while true; do sleep 0.01; done
`, cleaned)
	err, _ := cancelStream(t, script)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(cleaned); err != nil {
		t.Fatalf("brew did not finish its cleanup: %v", err)
	}
}

// A brew that ignores the interrupt is killed once the grace has passed.
func TestExecuteStreamCancelKillsAfterTheGrace(t *testing.T) {
	shortenInterruptGrace(t, 200*time.Millisecond)
	err, took := cancelStream(t, "trap '' INT\necho ready\nwhile true; do sleep 0.01; done\n")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if took < 200*time.Millisecond || took > 1500*time.Millisecond {
		t.Fatalf("the stop took %v, want the kill right after the grace", took)
	}
}

// A write that ends by itself and leaves a stray child on its output ends after
// killGroupDelay: the grace is only for a cancel.
func TestExecuteStreamStrayHolderAfterExitEndsSoon(t *testing.T) {
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid not available")
	}
	shortenKillGroupDelay(t, 100*time.Millisecond)
	pidFile := filepath.Join(t.TempDir(), "pid")
	r := writeFakeBrew(t, fmt.Sprintf("setsid sleep 30 &\necho $! > %s\nexit 0\n", pidFile))
	start := time.Now()
	out, errCh := r.ExecuteStream(context.Background(), "whatever")
	for range out {
	}
	if err := <-errCh; err != nil {
		t.Fatalf("a brew that exited 0 reported %v", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("the stream ended after %v, want about killGroupDelay", took)
	}
	waitForPid(t, pidFile)
}

// A write with no output, such as tap, gets the same stop as a stream, and
// reads as cancelled, not as a failure.
func TestExecuteWriteCancelLetsBrewCleanUp(t *testing.T) {
	dir := t.TempDir()
	ready, cleaned := filepath.Join(dir, "ready"), filepath.Join(dir, "cleaned")
	r := writeFakeBrew(t, fmt.Sprintf("trap 'echo done > %s; exit 130' INT\necho > %s\nwhile true; do sleep 0.01; done\n", cleaned, ready))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- NewTapsWriter(r, NewCache(time.Minute)).Tap(ctx, "user/tap") }()
	waitForFile(t, ready)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the tap did not end after the cancel")
	}
	if _, err := os.Stat(cleaned); err != nil {
		t.Fatalf("brew did not clean up: %v", err)
	}
}

// Once brew has ended, a child that ignored the interrupt does not hold the
// stop for the rest of the grace, and does not outlive it.
func TestCancelDoesNotWaitForAStrayChild(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	err, took := cancelStream(t, fmt.Sprintf("(trap '' INT; exec sleep 30) &\necho $! > %s\ntrap 'exit 130' INT\nsleep 0.2\necho ready\nwhile true; do sleep 0.01; done\n", pidFile))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if took > 3*time.Second {
		t.Fatalf("the stop took %v, want no wait for the child", took)
	}
	waitGone(t, waitForPid(t, pidFile))
}

// superviseTest starts Supervise for the test and returns its stop. The test's
// cleanup lets commands start again, for the tests after it.
func superviseTest(t *testing.T) (stop func()) {
	t.Helper()
	stop = Supervise()
	t.Cleanup(func() { Supervise() })
	return stop
}

// registered reports whether a running brew command has pid.
func registered(pid int) bool {
	procs.Lock()
	defer procs.Unlock()
	for p := range procs.running {
		if p.cmd.Process.Pid == pid {
			return true
		}
	}
	return false
}

// A read running at stop is killed with its whole group: its child is gone too,
// and Execute returns an error.
func TestSuperviseStopKillsRunningRead(t *testing.T) {
	r, pidFile := writeGrandchildBrew(t)
	stop := superviseTest(t)

	done := make(chan error, 1)
	go func() {
		_, err := r.Execute(context.Background(), "whatever")
		done <- err
	}()
	pid := waitForPid(t, pidFile)
	stop()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error after stop, got nil")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Execute did not return after stop")
	}
	waitGone(t, pid)
}

// A command that has ended is not kept in the registry.
func TestEndedReadIsNotRegistered(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	r := writeFakeBrew(t, fmt.Sprintf("echo $$ > %s\necho out\n", pidFile))
	superviseTest(t)

	if out, err := r.Execute(context.Background(), "whatever"); err != nil || strings.TrimSpace(string(out)) != "out" {
		t.Fatalf("Execute = %q, %v; want out, nil", out, err)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if registered(pid) {
		t.Fatalf("pid %d is still registered after it ended", pid)
	}
}

// Once stop has run, no brew command starts: a read, a write and a stream each
// return context.Canceled and brew never runs. Supervise lets them start again.
func TestCommandsAfterStopDoNotStart(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	r := writeFakeBrew(t, fmt.Sprintf("touch %s\necho out\n", ran))
	stop := superviseTest(t)
	stop()
	ctx := context.Background()

	if _, err := r.Execute(ctx, "read"); !errors.Is(err, context.Canceled) {
		t.Fatalf("read: err = %v, want context.Canceled", err)
	}
	if err := executeWrite(ctx, r, "pin", "x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("write: err = %v, want context.Canceled", err)
	}
	out, errCh := r.ExecuteStream(ctx, "stream")
	for range out {
	}
	if err := <-errCh; !errors.Is(err, context.Canceled) {
		t.Fatalf("stream: err = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(ran); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("brew ran after stop: %v", err)
	}

	Supervise()
	if out, err := r.Execute(ctx, "read"); err != nil || strings.TrimSpace(string(out)) != "out" {
		t.Fatalf("after Supervise: Execute = %q, %v; want out, nil", out, err)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Fatalf("brew did not run after Supervise: %v", err)
	}
}

// stop interrupts a running write once and does not kill it: brew traps the
// interrupt, takes 200 ms to clean up, and writes its file.
func TestStopInterruptsRunningWriteWithoutKilling(t *testing.T) {
	dir := t.TempDir()
	ready, cleaned := filepath.Join(dir, "ready"), filepath.Join(dir, "cleaned")
	interrupts := filepath.Join(dir, "interrupts")
	script := fmt.Sprintf("trap 'echo x >> %s; sleep 0.2; echo done > %s; exit 130' INT\necho > %s\nwhile true; do sleep 0.01; done\n", interrupts, cleaned, ready)
	r := writeFakeBrew(t, script)
	stop := superviseTest(t)

	done := make(chan error, 1)
	go func() { done <- executeWrite(context.Background(), r, "tap", "user/tap") }()
	waitForFile(t, ready)
	stop()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a write that exits 130 reported no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the write did not end after stop")
	}
	if _, err := os.Stat(cleaned); err != nil {
		t.Fatalf("brew was not interrupted to clean up: %v", err)
	}
	data, err := os.ReadFile(interrupts)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "x"); got != 1 {
		t.Fatalf("brew got %d interrupts, want 1", got)
	}
}
