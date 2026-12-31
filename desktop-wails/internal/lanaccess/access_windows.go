//go:build windows

package lanaccess

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type firewallSession struct {
	ready     windows.Handle
	stop      windows.Handle
	done      windows.Handle
	failed    windows.Handle
	process   windows.Handle
	mapping   windows.Handle
	view      uintptr
	disposed  bool
	exitError error
}

func supported() bool { return true }

func (s *firewallSession) active() bool { return s.state() == "active" }

func (s *firewallSession) state() string {
	if s.disposed {
		if s.exitError != nil {
			return "error"
		}
		return "idle"
	}
	result, err := windows.WaitForSingleObject(s.done, 0)
	if err != nil {
		return "error"
	}
	if result == uint32(windows.WAIT_TIMEOUT) {
		if s.process != 0 {
			if exited, _ := windows.WaitForSingleObject(s.process, 0); exited == windows.WAIT_OBJECT_0 {
				s.exitError = fmt.Errorf("Windows 授权终端已提前退出，临时规则清理未确认，请重新允许后重试")
				return "error"
			}
		}
		return "active"
	}
	if result, _ := windows.WaitForSingleObject(s.failed, 0); result == windows.WAIT_OBJECT_0 {
		return "error"
	}
	return "idle"
}

func (s *firewallSession) dispose() {
	if s.disposed {
		return
	}
	for _, h := range []windows.Handle{s.ready, s.stop, s.done, s.failed} {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
	}
	if s.view != 0 {
		_ = windows.UnmapViewOfFile(s.view)
		s.view = 0
	}
	for _, h := range []windows.Handle{s.mapping, s.process} {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
	}
	s.disposed = true
}

func (s *firewallSession) close() error {
	if s.disposed {
		return s.exitError
	}
	_ = windows.SetEvent(s.stop)
	handles := []windows.Handle{s.done}
	if s.process != 0 {
		handles = append(handles, s.process)
	}
	result, err := windows.WaitForMultipleObjects(handles, false, 15000)
	if err == nil && result == windows.WAIT_OBJECT_0+1 {
		s.exitError = fmt.Errorf("Windows 授权终端已退出，临时规则清理未确认，请重新允许后重试")
		s.dispose()
		return s.exitError
	}
	if err != nil || result != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("临时防火墙规则尚未完成清理，请重新允许局域网访问后再关闭")
	}
	failed, _ := windows.WaitForSingleObject(s.failed, 0)
	if failed == windows.WAIT_OBJECT_0 {
		s.exitError = s.resultError()
	}
	s.dispose()
	return s.exitError
}

func processStart(h windows.Handle) (uint64, error) {
	var created, exited, kernel, user windows.Filetime
	err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user)
	return uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime), err
}

func processImage(h windows.Handle) (string, error) {
	buffer := make([]uint16, 32768)
	size := uint32(len(buffer))
	if err := windows.QueryFullProcessImageName(h, 0, &buffer[0], &size); err != nil {
		return "", err
	}
	return filepath.Clean(strings.TrimPrefix(windows.UTF16ToString(buffer[:size]), `\\?\`)), nil
}

func eventName(pid uint32, token, label string) string {
	return "Local\\xcsave.LAN." + strconv.FormatUint(uint64(pid), 10) + "." + token + "." + label
}

func newEvents(pid uint32, token string) (*firewallSession, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: descriptor}
	s := &firewallSession{}
	for i, label := range []string{"ready", "stop", "done", "failed"} {
		name, _ := windows.UTF16PtrFromString(eventName(pid, token, label))
		h, err := windows.CreateEvent(&sa, 1, 0, name)
		if err != nil {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			s.dispose()
			return nil, err
		}
		switch i {
		case 0:
			s.ready = h
		case 1:
			s.stop = h
		case 2:
			s.done = h
		case 3:
			s.failed = h
		}
	}
	if err = s.createResult(&sa, strings.TrimSuffix(eventName(pid, token, ""), ".")); err != nil {
		s.dispose()
		return nil, err
	}
	return s, nil
}

func request() (session, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	started, err := processStart(windows.CurrentProcess())
	if err != nil {
		return nil, err
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(random)
	pid := uint32(os.Getpid())
	s, err := newEvents(pid, token)
	if err != nil {
		return nil, err
	}
	script, err := terminalScript(terminalRequest{PID: pid, Started: strconv.FormatUint(started, 10), Program: exe, Group: ownGroup(exe), Channel: strings.TrimSuffix(eventName(pid, token, ""), ".")})
	if err != nil {
		s.dispose()
		return nil, err
	}
	args, err := terminalArguments(script)
	if err != nil {
		s.dispose()
		return nil, err
	}
	// Only the fixed PowerShell worker is elevated; the application is not.
	if err = s.startTerminal(args); err != nil {
		s.dispose()
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return nil, fmt.Errorf("Windows 管理员授权已取消，未添加防火墙规则")
		}
		return nil, fmt.Errorf("无法启动 Windows 局域网授权终端：%w", err)
	}
	result, err := windows.WaitForMultipleObjects([]windows.Handle{s.ready, s.done, s.process}, false, uint32((90*time.Second)/time.Millisecond))
	if err == nil && result == windows.WAIT_OBJECT_0 && s.state() == "active" {
		return s, nil
	}
	var failure error
	if err != nil {
		failure = fmt.Errorf("无法等待 Windows 授权终端：%w", err)
	} else if result == uint32(windows.WAIT_TIMEOUT) {
		failure = fmt.Errorf("等待 Windows 授权终端超时，请查看终端提示后重试")
	} else if failed, _ := windows.WaitForSingleObject(s.failed, 0); failed == windows.WAIT_OBJECT_0 {
		failure = s.resultError()
	} else {
		var code uint32
		_ = windows.GetExitCodeProcess(s.process, &code)
		failure = fmt.Errorf("Windows 授权终端提前退出（%d），请查看终端中的错误", code)
	}
	_ = windows.SetEvent(s.stop)
	_, _ = windows.WaitForSingleObject(s.done, 15000)
	s.dispose()
	return nil, failure
}

func openSettings() error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(system, "control.exe"), "/name", "Microsoft.WindowsFirewall")
	cmd.SysProcAttr = externalHiddenWindow()
	if err = cmd.Start(); err == nil {
		go cmd.Wait()
	}
	return err
}

func openFirewallSettings() error { return openSettings() }
