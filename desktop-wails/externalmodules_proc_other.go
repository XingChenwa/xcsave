//go:build !windows && !darwin

package main

import (
	"os"
	"syscall"
)

func externalModuleSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func killExternalModuleProcess(process *os.Process) error {
	if process == nil {
		return nil
	}
	return process.Kill()
}
