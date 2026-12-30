//go:build unix

package brew

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// killGroupDelay bounds how long Wait keeps waiting for a child that exited
// but left its stdout or stderr open (a stray holder of the pipe). Past it,
// Wait closes the pipes and returns, so the stream always ends. Tests shorten it.
var killGroupDelay = 2 * time.Second

// setProcessGroup starts brew in a new session, so it is its own process group
// and has no controlling terminal. A cancelled context kills the whole group,
// so children brew started (curl, git, ruby helpers) die with it and release
// the pipes it holds. Without a controlling terminal, a read of /dev/tty fails
// at once, so sudo fails instead of stopping for a password nobody can type
// (Q-v2-11-b). A process in its own group under the terminal would be stopped.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = killGroupDelay
}

// interruptGrace is how long an interrupted brew has to clean up before its
// process group is killed. Tests shorten it.
var interruptGrace = 10 * time.Second

// interruptPoll is how often the grace looks whether the group is gone.
const interruptPoll = 20 * time.Millisecond

// brewProc is a brew command that has started and not ended. A write is
// interrupted when the program exits; a read is killed.
type brewProc struct {
	cmd   *exec.Cmd
	write bool
	once  sync.Once
	err   error
}

// procs holds the brew commands running now. refused is set by the stop that
// Supervise returns: from then on no command starts.
var procs = struct {
	sync.Mutex
	refused bool
	running map[*brewProc]struct{}
}{running: make(map[*brewProc]struct{})}

// interrupt sends brew's process group one interrupt, however often it is asked.
func (p *brewProc) interrupt() error {
	p.once.Do(func() { p.err = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGINT) })
	return p.err
}

// stop interrupts brew, waits up to interruptGrace for it to end, and kills
// what is left of its group. Once brew itself is gone there is no cleanup to
// wait for: a child that ignored the interrupt is killed at once.
func (p *brewProc) stop() error {
	if err := p.interrupt(); err != nil {
		return err
	}
	pid := p.cmd.Process.Pid
	for end := time.Now().Add(interruptGrace); time.Now().Before(end); time.Sleep(interruptPoll) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			break
		}
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

// startProc starts cmd and registers it until ended, which the caller calls once
// Wait has returned. A write is a cmd whose cancelled context interrupts brew's
// process group, as ctrl+c in a terminal does, and kills it only if it is still
// there after interruptGrace. On an interrupt brew puts back the version it was
// replacing and links it again (formula_installer.rb), and removes a partial
// clone (tap.rb); a kill leaves both half done. A read is killed at once by a
// cancel, as setProcessGroup sets it. Call it after setProcessGroup. A start
// refused by Supervise's stop returns context.Canceled.
//
// The grace is in Cancel and not in WaitDelay: WaitDelay also bounds the wait
// for a stray child after a normal exit, which must stay short.
func startProc(cmd *exec.Cmd, write bool) (ended func(), err error) {
	p := &brewProc{cmd: cmd, write: write}
	if write {
		cmd.Cancel = p.stop
	}
	// Held over Start, so Supervise's stop cannot miss a command that is starting.
	procs.Lock()
	defer procs.Unlock()
	if procs.refused {
		return nil, context.Canceled
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	procs.running[p] = struct{}{}
	return func() {
		procs.Lock()
		defer procs.Unlock()
		delete(procs.running, p)
	}, nil
}

// Supervise lets brew commands start, and returns stop for the program to call
// as it exits. stop refuses every command that has not started, interrupts each
// running write and kills the group of each running read. It does not wait. The
// program calls it because brew runs in its own session, so nothing else would
// stop it.
func Supervise() (stop func()) {
	procs.Lock()
	procs.refused = false
	procs.Unlock()
	return func() {
		procs.Lock()
		defer procs.Unlock()
		procs.refused = true
		for p := range procs.running {
			if p.write {
				_ = p.interrupt()
			} else {
				_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
			}
		}
	}
}
