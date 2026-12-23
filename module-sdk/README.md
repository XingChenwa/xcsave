# xcsave module SDK

The `wasimodule` package adapts an ordinary Go `http.Handler` to xcsave's WASI JSON transport. It uses only the Go standard library and does not start a network listener.

- `Serve(handler)`: one request per WASI instance; requires host 1.0.31+.
- `ServeStream(handler)`: a retained handler with little-endian length-prefixed JSON frames; requires host 1.0.46+ and `entry.transport: "stdio-stream-v1"`.
- `ServeIO` and `ServeStreamIO`: the same adapters with explicit input/output for native tests.

See [protocol and limits](../docs/PORTABLE-MODULES.zh-CN.md) and the [standalone note example](../examples/portable-note/). Run `go test ./...` in this directory. This SDK is separate from Public Core and contains no game-specific format handling.
