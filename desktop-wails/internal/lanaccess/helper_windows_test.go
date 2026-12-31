//go:build windows

package lanaccess

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestTerminalPayloadScope(t *testing.T) {
	script, err := terminalScript(terminalRequest{PID: 123, Started: "123456789", Program: `C:\Apps\中文 '工具\xcsave.exe`, Group: "group", Channel: "channel"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(script, `C:\Apps`) {
		t.Fatal("path was interpolated as code")
	}
	args, err := terminalArguments(script)
	if err != nil || len(args) > 30000 {
		t.Fatal(len(args), err)
	}
	for _, forbidden := range []string{"Set-NetFirewallProfile", "Set-NetConnectionProfile", "-ExecutionPolicy Bypass", "Invoke-Expression", "-RemoteAddress Any"} {
		if strings.Contains(script, forbidden) {
			t.Fatal("unexpected operation", forbidden)
		}
	}
	if unsafe.Sizeof(uintptr(0)) == 8 && unsafe.Sizeof(shellExecuteInfo{}) != 112 {
		t.Fatal("SHELLEXECUTEINFOW layout")
	}
}

func TestShellCOMInitializationCanRepeat(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	first, err := initializeShellCOM()
	if err != nil {
		t.Fatal(err)
	}
	defer first()
	second, err := initializeShellCOM()
	if err != nil {
		t.Fatal("S_FALSE is a successful initialization", err)
	}
	defer second()
}

const firewallFixture = `
$global:fakeRules = @{}
$global:added = 0
$global:removed = 0
function Import-Module { [CmdletBinding()]param($Name) }
function New-NetFirewallRule {
    [CmdletBinding()]param($PolicyStore,$Name,$Group,$DisplayName,$Program,$Protocol,$LocalPort,$RemoteAddress,$Direction,$Action,$Profile,$Enabled,$EdgeTraversalPolicy)
    if ($PolicyStore -ne 'PersistentStore' -or $RemoteAddress -ne 'LocalSubnet' -or $Direction -ne 'Inbound' -or $Action -ne 'Allow' -or $Profile -ne 'Any' -or $Enabled -ne 'True' -or $EdgeTraversalPolicy -ne 'Block') { throw 'wrong firewall scope' }
    if ($Protocol -eq 'TCP' -and ($LocalPort -join ',') -ne '1004,1005') { throw 'wrong TCP ports' }
    if ($Protocol -eq 'UDP' -and ($LocalPort -join ',') -ne '1006') { throw 'wrong UDP ports' }
    if ($testMode -eq 'add-failure' -and $Protocol -eq 'UDP') { throw 'simulated policy denied' }
    $global:added++
    $global:fakeRules[$Name] = [pscustomobject]@{Name=$Name;Group=$Group;Program=$Program;Enabled=$Enabled;Direction=$Direction;Action=$Action}
    return $global:fakeRules[$Name]
}
function Get-NetFirewallRule {
    [CmdletBinding()]param($PolicyStore,$Name)
    if ($Name -eq 'xcsave.LAN.v*') { return }
    return $global:fakeRules[$Name]
}
function Get-NetFirewallApplicationFilter {
    [CmdletBinding()]param([Parameter(ValueFromPipeline)]$InputObject)
    process { return [pscustomobject]@{Program=$InputObject.Program} }
}
function Remove-NetFirewallRule {
    [CmdletBinding()]param([Parameter(ValueFromPipeline)]$InputObject,$PolicyStore,$Name)
    process {
        if ($testMode -eq 'cleanup-failure') { throw 'simulated cleanup denied' }
        $global:removed++
        $global:fakeRules.Remove($InputObject.Name)
    }
}
`

func TestTerminalScriptLifecycleWithoutFirewallChanges(t *testing.T) {
	// The real PowerShell script runs with in-memory cmdlet substitutes.
	// No UAC request, console connection or real firewall modification occurs.
	for _, mode := range []string{"success", "add-failure", "cleanup-failure", "wrong-parent"} {
		t.Run(mode, func(t *testing.T) {
			random := make([]byte, 16)
			if _, err := rand.Read(random); err != nil {
				t.Fatal(err)
			}
			token := hex.EncodeToString(random)
			s, err := newEvents(uint32(os.Getpid()), token)
			if err != nil {
				t.Fatal(err)
			}
			defer s.dispose()
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			started, err := processStart(windows.CurrentProcess())
			if err != nil {
				t.Fatal(err)
			}
			if mode == "wrong-parent" {
				started++
			}
			script, err := terminalScript(terminalRequest{PID: uint32(os.Getpid()), Started: strconv.FormatUint(started, 10), Program: exe, Group: ownGroup(exe), Channel: strings.TrimSuffix(eventName(uint32(os.Getpid()), token, ""), ".")})
			if err != nil {
				t.Fatal(err)
			}
			system, err := windows.GetSystemDirectory()
			if err != nil {
				t.Fatal(err)
			}
			command := exec.Command(filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "$source = [Console]::In.ReadToEnd(); & ([scriptblock]::Create($source))")
			command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			command.Stdin = strings.NewReader("$testMode = '" + mode + "'\n" + firewallFixture + "\n" + script + "\nif ($global:added -ne 2 -or $global:removed -ne 2 -or $global:fakeRules.Count -ne 0) { throw 'Wrong cleanup result' }; Write-Host 'FAKE_RULES_CLEANED'\n")
			var output bytes.Buffer
			command.Stdout = &output
			command.Stderr = &output
			if err = command.Start(); err != nil {
				t.Fatal(err)
			}
			finished := false
			defer func() {
				if !finished {
					_ = command.Process.Kill()
					_ = command.Wait()
				}
			}()
			s.process, err = windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(command.Process.Pid))
			if err != nil {
				t.Fatal(err)
			}
			event := s.ready
			if mode == "add-failure" || mode == "wrong-parent" {
				event = s.done
			}
			state, err := windows.WaitForMultipleObjects([]windows.Handle{event, s.process}, false, 20000)
			if err != nil || state != windows.WAIT_OBJECT_0 {
				_ = command.Process.Kill()
				_ = command.Wait()
				finished = true
				t.Fatalf("terminal did not signal %s (%v, %v): %s", mode, state, err, output.String())
			}
			if mode == "success" || mode == "cleanup-failure" {
				closeErr := s.close()
				if mode == "success" && closeErr != nil {
					t.Fatal(closeErr)
				}
				if mode == "cleanup-failure" && (closeErr == nil || !strings.Contains(closeErr.Error(), "cleanup") || s.state() != "error") {
					t.Fatal("cleanup diagnostic lost", closeErr)
				}
			} else {
				detail := s.resultError().Error()
				want := "add-udp"
				if mode == "wrong-parent" {
					want = "verify-app"
				}
				if !strings.Contains(detail, want) {
					t.Fatal("wrong failure stage", detail)
				}
			}
			waitErr := command.Wait()
			finished = true
			if mode == "success" && waitErr != nil {
				t.Fatal(waitErr, output.String())
			}
			if mode == "success" && !strings.Contains(output.String(), "FAKE_RULES_CLEANED") {
				t.Fatal("cleanup was not checked", output.String())
			}
			if mode != "success" && waitErr == nil {
				t.Fatal("failure was reported as success", output.String())
			}
		})
	}
}

func TestTerminalChannelRejectsDuplicateAndInvalidResult(t *testing.T) {
	token := "9078de7f650948d8a259b09b3288f224"
	s, err := newEvents(uint32(os.Getpid()), token)
	if err != nil {
		t.Fatal(err)
	}
	defer s.dispose()
	if duplicate, err := newEvents(uint32(os.Getpid()), token); err == nil {
		duplicate.dispose()
		t.Fatal("duplicate channel accepted")
	}
	if !strings.Contains(s.resultError().Error(), "没有返回") {
		t.Fatal("empty result accepted")
	}
	if s.state() != "active" {
		t.Fatal(s.state())
	}
	_ = windows.SetEvent(s.failed)
	_ = windows.SetEvent(s.done)
	if s.state() != "error" {
		t.Fatal("failure hidden")
	}
	if s.close() == nil {
		t.Fatal("failure discarded")
	}
	if s.close() == nil {
		t.Fatal("repeated close hid failure")
	}
}

func TestObsoleteHelperNeverChangesFirewall(t *testing.T) {
	for _, args := range [][]string{{"-lan-firewall-helper"}, {"-lan-firewall-helper", "1", "1", strings.Repeat("a", 32)}} {
		if handled, code := RunHelper(args); !handled || code == 0 {
			t.Fatal(fmt.Sprint(args))
		}
	}
	if handled, _ := RunHelper([]string{"-version"}); handled {
		t.Fatal("version intercepted")
	}
}
