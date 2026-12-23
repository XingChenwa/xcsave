# Portable note

This Go WASI example exposes a native xcsave form and stores a note (up to 120 Unicode characters) in its own `/data` directory. It uses `ServeStream` and requires the **full xcsave client 1.0.46+**; Public Core does not load modules.

The manifest currently declares Windows and macOS. Add mobile hosts only after testing on those devices. No game files or private application directories are accessed.

See [build instructions and protocol](../../docs/PORTABLE-MODULES.zh-CN.md). Run `go test ./...` here for a native compile check. To publish your own variation, change the module ID, author and version before creating the ZIP.
