//go:build darwin || linux

// Package process launches and supervises a single Unix child process group.
package process

import (
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// ShutdownGrace is the interval between forwarding the first shutdown signal
// and escalating to SIGKILL.
const ShutdownGrace = time.Second

const executeAccess = 1 // POSIX X_OK.

var (
	ErrCommand      = errors.New("command must be a bare name or an absolute path")
	ErrPath         = errors.New("child PATH must contain only nonempty absolute entries")
	errNoExecutable = errors.New("command not found in child PATH")
	errStart        = errors.New("cannot start child process")
	errWait         = errors.New("cannot reap child process")
	errSignal       = errors.New("cannot signal child process group")
)

func executable(command string, env []string) (string, error) {
	if command == "" || strings.ContainsRune(command, 0) ||
		strings.ContainsRune(command, '/') && !filepath.IsAbs(command) {
		return "", ErrCommand
	}
	var dirs []string
	for _, assignment := range env {
		if path, ok := strings.CutPrefix(assignment, "PATH="); ok {
			dirs = strings.Split(path, ":")
			for _, dir := range dirs {
				if !filepath.IsAbs(dir) {
					return "", ErrPath
				}
			}
			break
		}
	}
	if filepath.IsAbs(command) {
		return command, nil
	}
	for _, dir := range dirs {
		// Preserve path traversal through symlinks in explicit PATH entries.
		candidate := dir + "/" + command
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() && syscall.Access(candidate, executeAccess) == nil {
			return candidate, nil
		}
	}
	return "", errNoExecutable
}

// Launch starts an executable directly. Shutdown receives only SIGINT and
// SIGTERM, and must be registered by the caller before preparation begins.
func Launch(argv, env []string, stdin, stdout, stderr *os.File, shutdown <-chan os.Signal) (int, error) {
	if len(argv) == 0 {
		return 0, ErrCommand
	}
	path, err := executable(argv[0], env)
	if err != nil {
		return 0, err
	}
	// Register before spawning so even a child that exits immediately is reaped.
	childEvents := make(chan os.Signal, 1)
	signal.Notify(childEvents, syscall.SIGCHLD)
	defer signal.Stop(childEvents)

	select {
	case sig := <-shutdown:
		return 128 + int(sig.(syscall.Signal)), nil
	default:
	}
	if env == nil {
		env = []string{}
	}
	child, err := os.StartProcess(path, argv, &os.ProcAttr{
		Env:   env,
		Files: []*os.File{stdin, stdout, stderr},
		Sys:   &syscall.SysProcAttr{Setpgid: true},
	})
	if err != nil {
		return 0, errStart
	}
	// Wait4 owns the reap. Release closes any Go-managed process handle.
	defer child.Release()
	return supervise(child.Pid, childEvents, shutdown)
}

func supervise(pid int, childEvents, shutdown <-chan os.Signal) (int, error) {
	// Waiting and signaling share this loop. Once Wait4 reaps the leader,
	// the group ID is no longer ours to signal.
	for {
		select {
		case sig := <-shutdown:
			return stopGroup(pid, sig.(syscall.Signal), shutdown)
		default:
		}

		reaped, status, err := waitChild(pid, syscall.WNOHANG)
		if err != nil || reaped {
			return status, err
		}

		select {
		case sig := <-shutdown:
			return stopGroup(pid, sig.(syscall.Signal), shutdown)
		case <-childEvents:
		}
	}
}

func stopGroup(pid int, first syscall.Signal, shutdown <-chan os.Signal) (int, error) {
	timer := time.NewTimer(ShutdownGrace)
	defer timer.Stop()
	signalFailed := !sendSignal(-pid, first)
	// Keep the leader unreaped through escalation so its ID cannot be
	// recycled, even if descendants outlive a leader that exits gracefully.
	for {
		select {
		case sig := <-shutdown:
			if !sendSignal(-pid, sig.(syscall.Signal)) {
				signalFailed = true
			}
		case <-timer.C:
			if !sendSignal(-pid, syscall.SIGKILL) {
				signalFailed = true
			}
			// The leader may have moved out of the original group.
			if !sendSignal(pid, syscall.SIGKILL) {
				signalFailed = true
			}
			_, status, err := waitChild(pid, 0)
			if err == nil && signalFailed {
				err = errSignal
			}
			return status, err
		}
	}
}

func sendSignal(pid int, sig syscall.Signal) bool {
	err := syscall.Kill(pid, sig)
	return err == nil || err == syscall.ESRCH || groupSignalTargetGone(pid, err)
}

func waitChild(pid, options int) (bool, int, error) {
	var status syscall.WaitStatus
	for {
		reaped, err := syscall.Wait4(pid, &status, options, nil)
		switch {
		case err == syscall.EINTR:
			continue
		case err != nil:
			return false, 0, errWait
		case reaped == 0:
			return false, 0, nil
		case status.Exited():
			return true, status.ExitStatus(), nil
		case status.Signaled():
			return true, 128 + int(status.Signal()), nil
		}
	}
}
