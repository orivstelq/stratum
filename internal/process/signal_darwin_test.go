package process

import (
	"os"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestShutdownAfterGroupLeaderExits(t *testing.T) {
	const childMarker = "STRATUM_TEST_ZOMBIE_LEADER"
	if os.Getenv(childMarker) == "1" {
		os.Exit(23)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child, err := os.StartProcess(exe, []string{exe, "-test.run=^TestShutdownAfterGroupLeaderExits$"}, &os.ProcAttr{
		Env: []string{childMarker + "=1"},
		Sys: &syscall.SysProcAttr{Setpgid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	reaped := false
	t.Cleanup(func() {
		if !reaped {
			_ = child.Kill()
			_, _ = child.Wait()
		}
		_ = child.Release()
	})

	pid := child.Pid
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
		if err != nil {
			t.Fatal(err)
		}
		if info.Proc.P_stat == zombieState {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("group leader did not exit")
		}
		time.Sleep(5 * time.Millisecond)
	}

	t.Logf("unreaped leader: group SIGKILL=%v, direct SIGKILL=%v",
		syscall.Kill(-pid, syscall.SIGKILL), syscall.Kill(pid, syscall.SIGKILL))
	if groupSignalTargetGone(pid, syscall.EPERM) ||
		groupSignalTargetGone(-pid, syscall.EINVAL) ||
		groupSignalTargetGone(-syscall.Getpgrp(), syscall.EPERM) {
		t.Fatal("a direct, unrelated, or live-group signal error was suppressed")
	}
	status, err := stopGroup(pid, syscall.SIGTERM, nil)
	reaped = err != errWait
	if err != nil || status != 23 {
		t.Fatalf("retained child exit status: got %d, %v; want 23", status, err)
	}
}
