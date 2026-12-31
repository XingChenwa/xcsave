package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	wasisys "github.com/tetratelabs/wazero/sys"
)

// Stderr is diagnostic, never a protocol frame. Accept excess writes while
// retaining only a bounded tail, so verbose modules cannot fail on a full log.
type portableDiagnosticOutput struct {
	mu   sync.Mutex
	tail []byte
}

func (out *portableDiagnosticOutput) Write(data []byte) (int, error) {
	out.mu.Lock()
	defer out.mu.Unlock()
	const limit = 64 << 10
	n := len(data)
	if n >= limit {
		out.tail = append(out.tail[:0], data[n-limit:]...)
	} else {
		if len(out.tail)+n > limit {
			out.tail = append(out.tail[:0], out.tail[len(out.tail)+n-limit:]...)
		}
		out.tail = append(out.tail, data...)
	}
	return n, nil
}

func (out *portableDiagnosticOutput) text() string {
	out.mu.Lock()
	defer out.mu.Unlock()
	return strings.ToLower(string(out.tail))
}

type portableFailure struct {
	cause   error
	code    string
	exit    uint32
	message string
}

func (failure *portableFailure) Error() string { return failure.message }
func (failure *portableFailure) Unwrap() error { return failure.cause }

func portableGuestFailure(err error, diagnostic *portableDiagnosticOutput) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	failure := &portableFailure{cause: err, code: "module_exited"}
	var exit *wasisys.ExitError
	if errors.As(err, &exit) {
		failure.exit = exit.ExitCode()
	}
	text := diagnostic.text()
	switch {
	case strings.Contains(text, "memoryerror"), strings.Contains(text, "out of memory"), strings.Contains(text, "cannot allocate memory"):
		failure.code = "module_memory_limit"
		failure.message = "模块内存不足，请先关闭其他编辑器，选择单个存档槽再打开；仍失败时请更新模块并导出客户端日志。不要删除原备份。"
	case strings.Contains(text, "no module named"), strings.Contains(text, "can't open file"), strings.Contains(text, "failed to get the python codec"), strings.Contains(text, "no such file or directory"):
		failure.code = "module_resource_missing"
		failure.message = "模块启动所需的文件不可用。请先保存其他编辑器，再更新或重新安装该模块后重试；iOS 请更新应用。请保留存档备份。"
	case strings.Contains(text, "unrecognized arguments"), strings.Contains(text, "usage:"):
		failure.code = "module_entry_arguments"
		failure.message = "模块启动参数不兼容，请更新客户端及该模块后重新打开；仍失败时请提供模块名称、版本和客户端日志。"
	default:
		prefix := "WASM 模块运行已中断"
		if exit != nil {
			prefix = fmt.Sprintf("WASM 会话已结束（退出码 %d）", failure.exit)
		}
		failure.message = prefix + "。请停止该模块后重新选择存档，并更新客户端及模块；若仍失败，请导出客户端日志并提供模块名称和报错发生的步骤。未保存的编辑可能未写入，请保留原备份。"
	}
	return failure
}

func (p *portableModule) failure() error {
	p.lifecycle.Lock()
	defer p.lifecycle.Unlock()
	if p.guestFailure != nil {
		return p.guestFailure
	}
	if p.closed {
		return errors.New("模块会话已关闭，请停止模块后重新选择存档")
	}
	return nil
}

func (p *portableModule) rememberFailure(err error) error {
	p.lifecycle.Lock()
	if p.guestFailure == nil && !p.closed {
		p.guestFailure = err
	}
	if p.guestFailure != nil {
		err = p.guestFailure
	}
	p.lifecycle.Unlock()
	return err
}
