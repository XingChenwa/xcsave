module xcsave.fun/mobile-engine

go 1.26.0

require (
	xcsave.fun/mobile-console v0.0.0
	xcsave/native-modules v0.0.0
)

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/mobile v0.0.0-20261210021432-8278c22f72ca // indirect
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/tools v0.54.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.64.0 // indirect
	xcsave/modulehub v0.0.0 // indirect
	xcsavebeta v0.0.0 // indirect
)

replace xcsave/native-modules => ../../native-modules

replace xcsave.fun/mobile-console => ../consolecore

replace xcsavebeta => ../../desktop-wails

replace xcsave/modulehub => ../../modulehub

tool (
	golang.org/x/mobile/cmd/gobind
	golang.org/x/mobile/cmd/gomobile
)
