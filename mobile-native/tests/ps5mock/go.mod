module xcsave.fun/mobile-ps5mock

go 1.26.0

require (
	modernc.org/sqlite v1.64.0
	xcsave.fun/mobile-console v0.0.0
	xcsave.fun/mobile-engine v0.0.0
	xcsavebeta v0.0.0
)

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/sys v0.51.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	xcsave/modulehub v0.0.0 // indirect
	xcsave/native-modules v0.0.0 // indirect
)

replace xcsave.fun/mobile-console => ../../consolecore

replace xcsave.fun/mobile-engine => ../../engine

replace xcsavebeta => ../../../desktop-wails

replace xcsave/modulehub => ../../../modulehub

replace xcsave/native-modules => ../../../native-modules
