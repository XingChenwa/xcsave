//go:build android && cgo

package ps5

/*
#cgo LDFLAGS: -landroid
#include <android/multinetwork.h>
*/
import "C"

import (
	"os"
	"syscall"
)

func bindAndroidSocket(handle uint64, fd uintptr) error {
	result, err := C.android_setsocknetwork(C.net_handle_t(handle), C.int(fd))
	if result == 0 {
		return nil
	}
	if err == nil {
		err = syscall.EINVAL
	}
	return os.NewSyscallError("android_setsocknetwork", err)
}
