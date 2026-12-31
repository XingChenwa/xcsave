package lanaccess

import (
	"strings"
	"testing"
)

func TestMacFirewallScopeAndBundle(t *testing.T) {
	for _, exe := range []string{"/Applications/xcsave.app/Contents/MacOS/xcsave", "/Users/demo/Applications/保存 '工具.app/Contents/MacOS/xcsave"} {
		bundle, err := macApplication(exe)
		if err != nil || bundle+"/Contents/MacOS/xcsave" != exe {
			t.Fatal(bundle, err)
		}
	}
	for _, exe := range []string{"xcsave", "/tmp/xcsave", "/Applications/app/Contents/MacOS/xcsave", "/Applications/xcsave.app/Contents/MacOS/tool", "/Applications/xcsave.app/Contents/MacOS/other/xcsave"} {
		if _, err := macApplication(exe); err == nil {
			t.Fatal("accepted non-bundle", exe)
		}
	}
	for _, required := range []string{"--add ", "--unblockapp ", "--getappblocked ", "quoted form of appPath", "with administrator privileges"} {
		if !strings.Contains(macFirewallScript, required) {
			t.Fatal("missing scoped operation", required)
		}
	}
	for _, forbidden := range []string{"--setglobalstate", "--setblockall", "--setallowsigned", "defaults write", "tccutil", "System Events"} {
		if strings.Contains(macFirewallScript, forbidden) {
			t.Fatal("unexpected global operation", forbidden)
		}
	}
}
