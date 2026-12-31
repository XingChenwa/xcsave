package main

import (
	"embed"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"xcsavebeta/internal/lanaccess"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Wails v3 embeds the built frontend from frontend/dist.
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if handled, code := lanaccess.RunHelper(os.Args[1:]); handled {
		os.Exit(code)
	}
	// xcsave.exe -version  (used by build scripts and smoke checks)
	if len(os.Args) > 1 && (os.Args[1] == "-version" || os.Args[1] == "--version") {
		fmt.Println(desktopVersionLine())
		return
	}
	// xcsave.exe -selftest [save]  (headless host smoke check)
	if len(os.Args) > 1 && os.Args[1] == "-selftest" {
		path := ""
		if len(os.Args) > 2 {
			path = os.Args[2]
		}
		if err := runSelfTest(path); err != nil {
			fmt.Fprintln(os.Stderr, "selftest failed:", err)
			os.Exit(1)
		}
		return
	}

	logs := newClientLog(accountDataDir())
	defer func() {
		if p := recover(); p != nil {
			logs.crash("客户端", debug.Stack())
			panic(p)
		}
	}()
	desktop := newDesktopWithLogs(logs)
	defer desktop.lan.Close()
	if _, err := desktop.acceptAppLink(os.Args[1:]); err != nil {
		logs.failure("app", "打开官网模块", err)
	}
	defer desktop.CancelModuleTransfer()
	defer desktop.ShutdownExternalModules()
	hostAssets := application.AssetFileServerFS(assets)
	options := application.Options{
		Name:         betaProductName,
		ErrorHandler: logs.handleHostError,
		PostShutdown: logs.endSession,
		Windows:      application.WindowsOptions{WebviewUserDataPath: webviewDataDir()},
		Mac:          application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		ShouldQuit:   shouldQuitDesktop,
		Description:  "xcsave · 多游戏存档工作台（桌面端，Wails v3）",
		Services: []application.Service{
			application.NewService(desktop),
		},
		Assets: application.AssetOptions{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// A module frame must never load the desktop shell inside itself.
				w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
				hostAssets.ServeHTTP(w, r)
			}),
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: betaSingleInstanceID,
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if isInstallExitRequest(data.Args) {
					showDesktopWindow()
					application.Get().Event.Emit("shell:install")
					return
				}
				link, err := desktop.acceptAppLink(data.Args)
				if err != nil {
					logs.failure("app", "打开官网模块", err)
				}
				if link.ID != 0 {
					application.Get().Event.Emit("app:link", link)
				}
				showDesktopWindow()
			},
		},
	}
	configureMobileOptions(&options)
	app := application.New(options)
	// An installer helper may acquire the single-instance lock after the old
	// process exits. In that case, leave without opening a second client.
	if isInstallExitRequest(os.Args) {
		return
	}

	logs.beginSession()
	if _, err := desktop.StartHostBridge(); err != nil {
		logs.failure("app", "启动模块桥接服务", err)
	} else {
		defer desktop.StopHostBridge()
	}
	defer desktop.ShutdownExternalModules()
	width, height, minWidth, minHeight := 1440, 900, 1024, 660
	if isMobileHost() {
		width, height, minWidth, minHeight = 390, 844, 320, 480
	}
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		EnableFileDrop:   true,
		Title:            "xcsave",
		Width:            width,
		Height:           height,
		MinWidth:         minWidth,
		MinHeight:        minHeight,
		Frameless:        !isMobileHost(),
		BackgroundColour: application.NewRGB(243, 245, 249),
		URL:              "/",
	})

	connectShell(app, win)
	if runtime.GOOS == "darwin" || isMobileHost() {
		// Launch Services delivers both cold and warm links as Apple events,
		// not as arguments. Keep the existing validation and startup mailbox.
		app.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl, func(event *application.ApplicationEvent) {
			link, err := desktop.acceptAppLink([]string{"--open-url", event.Context().URL()})
			if err != nil {
				logs.failure("app", "打开官网链接", err)
				return
			}
			showDesktopWindow()
			if link.ID != 0 {
				app.Event.Emit("app:link", link)
			}
		})
	}
	defer stopNotifier()
	win.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		target := event.Context().DropTargetDetails()
		if target != nil && target.ElementID == "module-drop" {
			app.Event.Emit("module-drop", event.Context().DroppedFiles())
			return
		}
		if target != nil && target.ElementID == "save-drop" {
			app.Event.Emit("save-drop", event.Context().DroppedFiles())
		}
	})
	if err := app.Run(); err != nil {
		logs.failure("app", "运行客户端", err)
		log.Fatal(err)
	}
}
