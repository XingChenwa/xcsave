//go:build !windows && (!darwin || ios)

package lanaccess

import "fmt"

func supported() bool             { return false }
func request() (session, error)   { return nil, fmt.Errorf("此系统暂不提供局域网授权助手") }
func openSettings() error         { return fmt.Errorf("请在系统设置中管理局域网权限") }
func openFirewallSettings() error { return openSettings() }
