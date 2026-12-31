//go:build windows

package lanaccess

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

//go:embed firewall_windows.ps1
var terminalSource string

const terminalResultSize = 4096

// SHELLEXECUTEINFOW. SEE_MASK_NOCLOSEPROCESS keeps a waitable worker handle.
type shellExecuteInfo struct {
	Size       uint32
	Mask       uint32
	Window     windows.Handle
	Verb       *uint16
	File       *uint16
	Parameters *uint16
	Directory  *uint16
	Show       int32
	Instance   windows.Handle
	IDList     uintptr
	Class      *uint16
	ClassKey   windows.Handle
	HotKey     uint32
	Icon       windows.Handle
	Process    windows.Handle
}

func (s *firewallSession) startTerminal(arguments string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	uninitialize, err := initializeShellCOM()
	if err != nil {
		return err
	}
	defer uninitialize()
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"))
	args, _ := windows.UTF16PtrFromString(arguments)
	directory, _ := windows.UTF16PtrFromString(system)
	info := shellExecuteInfo{Mask: 0x40 | 0x100, Verb: verb, File: file, Parameters: args, Directory: directory, Show: windows.SW_SHOWNORMAL}
	info.Size = uint32(unsafe.Sizeof(info))
	call := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	result, _, callErr := call.Call(uintptr(unsafe.Pointer(&info)))
	if result == 0 {
		return callErr
	}
	if info.Process == 0 {
		return fmt.Errorf("Windows 没有返回授权终端进程")
	}
	s.process = info.Process
	return nil
}

func initializeShellCOM() (func(), error) {
	err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED|ole.COINIT_DISABLE_OLE1DDE)
	if err != nil {
		var code *ole.OleError
		if !errors.As(err, &code) {
			return nil, err
		}
		switch code.Code() {
		case 1: // S_FALSE: already initialized with this model; still balance it.
		case 0x80010106: // RPC_E_CHANGED_MODE: caller already initialized COM.
			return func() {}, nil
		default:
			return nil, err
		}
	}
	return ole.CoUninitialize, nil
}

type terminalRequest struct {
	PID     uint32 `json:"pid"`
	Started string `json:"started"`
	Program string `json:"program"`
	Group   string `json:"group"`
	Channel string `json:"channel"`
}

func ownGroup(exe string) string {
	digest := sha256.Sum256([]byte(strings.ToUpper(exe)))
	return "xcsave.LocalNetwork.v1." + hex.EncodeToString(digest[:12])
}

func terminalScript(data terminalRequest) (string, error) {
	encoded, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	return strings.Replace(terminalSource, "__XCSAVE_DATA__", base64.StdEncoding.EncodeToString(encoded), 1), nil
}

func terminalArguments(script string) (string, error) {
	units := utf16.Encode([]rune(script))
	raw := make([]byte, 2*len(units))
	for i, v := range units {
		binary.LittleEndian.PutUint16(raw[2*i:], v)
	}
	args := "-NoLogo -NoProfile -EncodedCommand " + base64.StdEncoding.EncodeToString(raw)
	if len(args) > 30000 {
		return "", fmt.Errorf("局域网授权终端参数过长")
	}
	return args, nil
}

func (s *firewallSession) resultError() error {
	if s.view == 0 {
		return fmt.Errorf("Windows 授权终端没有返回失败详情")
	}
	data := unsafe.Slice((*byte)(unsafe.Pointer(s.view)), terminalResultSize)
	size := int(binary.LittleEndian.Uint32(data[:4]))
	if size <= 0 || size > terminalResultSize-4 {
		return fmt.Errorf("Windows 授权终端没有返回失败详情")
	}
	var result struct {
		Stage   string `json:"stage"`
		Message string `json:"message"`
		Code    int64  `json:"code"`
	}
	if json.Unmarshal(data[4:4+size], &result) != nil || result.Message == "" {
		return fmt.Errorf("Windows 授权终端返回的诊断无效")
	}
	return fmt.Errorf("Windows firewall terminal [%s, 0x%08X]: %s", result.Stage, uint32(result.Code), result.Message)
}

func (s *firewallSession) createResult(sa *windows.SecurityAttributes, name string) error {
	label, _ := windows.UTF16PtrFromString(name + ".result")
	mapping, err := windows.CreateFileMapping(windows.InvalidHandle, sa, windows.PAGE_READWRITE, 0, terminalResultSize, label)
	if err != nil {
		if mapping != 0 {
			_ = windows.CloseHandle(mapping)
		}
		return err
	}
	s.mapping = mapping
	s.view, err = windows.MapViewOfFile(mapping, windows.FILE_MAP_READ|windows.FILE_MAP_WRITE, 0, 0, terminalResultSize)
	return err
}
