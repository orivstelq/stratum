package process

import (
	"syscall"

	"golang.org/x/sys/unix"
)

const zombieState = 5 // SZOMB in Darwin's sys/proc.h.

func groupSignalTargetGone(pid int, err error) bool {
	if pid >= -1 || err != syscall.EPERM {
		return false
	}
	// Darwin's killpg1 skips zombies. A group containing only unreaped
	// processes can yield EPERM even though there is no live target.
	members, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", -pid)
	if err != nil {
		return false
	}
	for _, member := range members {
		if member.Proc.P_stat != zombieState {
			return false
		}
	}
	return true
}
