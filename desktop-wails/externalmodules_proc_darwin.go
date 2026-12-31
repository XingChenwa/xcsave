package main

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func externalModuleSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func killExternalModuleProcess(process *os.Process) error {
	if process == nil {
		return nil
	}
	// Each child has a dedicated session. Its process group may still contain
	// a web server even after its launcher exits in response to stdin EOF.
	if pid := process.Pid; pid > 1 && pid != unix.Getpgrp() {
		if err := unix.Kill(-pid, unix.SIGKILL); err == nil {
			return nil
		}
	}
	return process.Kill()
}
