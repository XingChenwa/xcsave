//go:build android && !cgo

package ps5

import "fmt"

func bindAndroidSocket(uint64, uintptr) error {
	return fmt.Errorf("此 Android 构建缺少 NDK 单 socket 网络绑定")
}
