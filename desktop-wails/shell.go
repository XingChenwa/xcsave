package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

//go:embed build/appicon.png
var trayImage []byte

type windowPlacement struct {
	X, Y, W, H int
	Max        bool
}

var shellState struct {
	tray, remember, exiting, ready atomic.Bool
	window                         *application.WebviewWindow
	once                           sync.Once
	notifier                       *notifications.NotificationService
	notificationMu                 sync.Mutex
}

func windowFile() string { return filepath.Join(accountDataDir(), "placement.json") }
func rememberPlacement() {
	w := shellState.window
	if w == nil || !shellState.remember.Load() || w.IsMinimised() {
		return
	}
	x, y := w.Position()
	width, height := w.Size()
	_ = writeStoreJSON(windowFile(), windowPlacement{x, y, width, height, w.IsMaximised()})
}

func showDesktopWindow() {
	if win := shellState.window; win != nil && !shellState.exiting.Load() {
		win.Show()
		if win.IsMinimised() {
			win.UnMinimise()
		}
		win.Focus()
	}
}

// AppKit can ask to terminate on the main thread, including when the app
// is hidden. Let the editor finish its asynchronous save/discard check
// before ExitShell requests termination again.
func shouldQuitDesktop() bool {
	if runtime.GOOS != "darwin" || shellState.exiting.Load() || !shellState.ready.Load() {
		return true
	}
	go func() {
		showDesktopWindow()
		application.Get().Event.Emit("shell:exit")
	}()
	return false
}

func connectShell(app *application.App, win *application.WebviewWindow) {
	shellState.window = win
	if isMobileHost() {
		return
	}
	show := showDesktopWindow
	tray := app.SystemTray.New()
	tray.SetTooltip("xcsave")
	menu := application.NewMenu()
	menu.Add("打开 xcsave").OnClick(func(*application.Context) { show() })
	menu.Add("任务中心").OnClick(func(*application.Context) { show(); app.Event.Emit("tasks:open") })
	menu.Add("退出").OnClick(func(*application.Context) { show(); app.Event.Emit("shell:exit") })
	tray.SetIcon(trayImage).SetMenu(menu).OnClick(show)
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		rememberPlacement()
		if shellState.tray.Load() && !shellState.exiting.Load() {
			e.Cancel()
			win.Hide()
		} else if !shouldQuitDesktop() {
			e.Cancel()
		}
	})
}
func (d *Desktop) ConfigureShell(tray, remember bool) {
	if isMobileHost() {
		return
	}
	shellState.tray.Store(tray)
	shellState.remember.Store(remember)
	shellState.ready.Store(true)
	shellState.once.Do(func() {
		if !remember || shellState.window == nil {
			return
		}
		data, e := os.ReadFile(windowFile())
		var p windowPlacement
		if e != nil || json.Unmarshal(data, &p) != nil || p.W < 1024 || p.H < 660 || p.W > 16000 || p.H > 10000 {
			return
		}
		w := shellState.window
		for _, s := range application.Get().Screen.GetAll() {
			b := s.Bounds
			if p.X+120 > b.X && p.X+120 < b.X+b.Width && p.Y >= b.Y-12 && p.Y+55 < b.Y+b.Height {
				w.SetSize(min(b.Width, p.W), min(b.Height, p.H))
				w.SetPosition(p.X, p.Y)
				if p.Max {
					w.Maximise()
				}
				return
			}
		}
	})
}
func (d *Desktop) ExitShell() {
	rememberPlacement()
	shellState.exiting.Store(true)
	application.Get().Quit()
}

func isInstallExitRequest(args []string) bool {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		args = args[1:]
	}
	return len(args) == 1 && args[0] == "-prepare-install"
}

// Never interrupt a transfer, a file write or a running third-party editor.
func (d *Desktop) InstallExitBlocker() string {
	m := d.moduleTransfers()
	m.mu.Lock()
	active := m.active
	m.mu.Unlock()
	if active {
		return "下载或安装任务正在进行，请等待任务结束后重试。"
	}
	if d.ps5transfer != nil {
		d.ps5transfer.mu.Lock()
		busy := d.ps5transfer.run != nil || d.ps5transfer.uploadRun != nil
		d.ps5transfer.mu.Unlock()
		if busy {
			return "PS5 传输正在进行，请等待任务结束后重试。"
		}
	}
	d.externalMu.Lock()
	rt := d.external
	d.externalMu.Unlock()
	if rt != nil {
		rt.mu.Lock()
		busy := len(rt.running) > 0
		rt.mu.Unlock()
		if busy {
			return "编辑模块仍在运行，请保存并停止模块后重试安装。"
		}
	}
	return ""
}

// Start the system notifier only after the user opts in.
func (d *Desktop) NotifyTask(kind string) error {
	text, ok := map[string]string{"done": "任务已完成", "error": "任务未完成，请打开任务中心查看", "inbox": "收到新消息", "test": "已开启桌面通知"}[kind]
	if !ok {
		return errors.New("通知类型无效")
	}
	shellState.notificationMu.Lock()
	defer shellState.notificationMu.Unlock()
	if shellState.notifier == nil {
		n := notifications.New()
		if err := n.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
			return err
		}
		shellState.notifier = n
	}
	return shellState.notifier.SendNotification(notifications.NotificationOptions{ID: rand.Text(), Title: "xcsave", Body: text})
}
func stopNotifier() {
	shellState.notificationMu.Lock()
	defer shellState.notificationMu.Unlock()
	if shellState.notifier != nil {
		_ = shellState.notifier.ServiceShutdown()
	}
}
