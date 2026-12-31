//go:build windows

package main

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

func externalModuleSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true}
}

func killExternalModuleProcess(process *os.Process) error {
	if process == nil {
		return nil
	}
	// taskkill already terminates the root. A second TerminateProcess can
	// report access denied while Windows is still completing the exit.
	cmd := exec.Command("taskkill", "/PID", strconv.Itoa(process.Pid), "/T", "/F")
	cmd.SysProcAttr = externalModuleSysProcAttr()
	if err := cmd.Run(); err == nil {
		return nil
	}
	return process.Kill()
}
