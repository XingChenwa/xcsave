package main

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestDarwinModuleStopIsolatedGroup(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sleep", "15")
	cmd.SysProcAttr = externalModuleSysProcAttr()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	group, err := unix.Getpgid(cmd.Process.Pid)
	if err != nil || group != cmd.Process.Pid || group == unix.Getpgrp() {
		t.Fatalf("expected a dedicated process group, got %d, %v", group, err)
	}
	if err := killExternalModuleProcess(cmd.Process); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil || ctx.Err() != nil {
		t.Fatalf("expected prompt module termination, got %v, %v", err, ctx.Err())
	}
}
