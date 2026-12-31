//go:build windows

package lanaccess

import "syscall"

// Kept only to reject the old private entry point before opening the UI.
// Firewall changes now run through the system PowerShell terminal.
func RunHelper(args []string) (bool, int) {
	return len(args) > 0 && args[0] == "-lan-firewall-helper", 1
}

func externalHiddenWindow() *syscall.SysProcAttr { return &syscall.SysProcAttr{HideWindow: true} }
