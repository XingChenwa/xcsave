package main

import (
	"embed"
	"fmt"
	"github.com/wailsapp/wails/v3/pkg/application"
	"os"
)

//go:embed all:frontend/dist
var assets embed.FS

const sourceSnapshot = "1.0.46"
const publicVersion = "1.0.46-public-core.1"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-version" {
		fmt.Printf("xcsave %s (source snapshot %s)\n", publicVersion, sourceSnapshot)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-selftest" {
		if err := selftest(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("selftest ok: public core; local files only")
		return
	}
	app := application.New(application.Options{
		Name:        "xcsave Public Core",
		Description: "General UI, local files and themes",
		Services:    []application.Service{application.NewService(&Core{})},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Windows:     application.WindowsOptions{WebviewUserDataPath: publicDataDir() + "/webview"},
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "xcsave Public Core", Width: 1280, Height: 860, MinWidth: 800, MinHeight: 600,
		BackgroundColour: application.NewRGB(241, 245, 251), URL: "/",
	})
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
