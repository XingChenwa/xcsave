package lanaccess

import (
	"fmt"
	"path"
	"strings"
)

// The only privileged operations target the currently running application.
// AppleScript's quoted form handles the path as a shell argument, not code.
const macFirewallScript = `on run argv
    set appPath to item 1 of argv
    set fwPath to "/usr/libexec/ApplicationFirewall/socketfilterfw"
    set addCommand to quoted form of fwPath & " --add " & quoted form of appPath
    set allowCommand to quoted form of fwPath & " --unblockapp " & quoted form of appPath
    set checkCommand to quoted form of fwPath & " --getappblocked " & quoted form of appPath
    return do shell script (addCommand & " && " & allowCommand & " && " & checkCommand) with administrator privileges
end run`

func macApplication(executable string) (string, error) {
	executable = path.Clean(executable)
	const suffix = "/Contents/MacOS/xcsave"
	if !strings.HasPrefix(executable, "/") || !strings.HasSuffix(executable, suffix) {
		return "", fmt.Errorf("请从 xcsave.app 启动后配置传入连接")
	}
	bundle := strings.TrimSuffix(executable, suffix)
	if !strings.HasSuffix(strings.ToLower(bundle), ".app") {
		return "", fmt.Errorf("无法确认 xcsave 应用目录")
	}
	return bundle, nil
}
