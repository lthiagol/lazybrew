//go:build !unix

package brew

import "os/exec"

// setProcessGroup is a no-op where process groups are not available: a
// cancelled context kills brew alone, as before.
func setProcessGroup(cmd *exec.Cmd) {}

// startProc starts cmd: a cancelled context kills it at once here.
func startProc(cmd *exec.Cmd, write bool) (ended func(), err error) { return func() {}, cmd.Start() }

// Supervise is a no-op here: commands start as before, and nothing is stopped
// as the program exits.
func Supervise() (stop func()) { return func() {} }
