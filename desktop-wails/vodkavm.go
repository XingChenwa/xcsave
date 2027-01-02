package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	wasisys "github.com/tetratelabs/wazero/sys"
)

// Source and dependency checksums are in the bundle's build.json. The four
// upstream files are unchanged; only filesystem operations are invoked.
//
//go:embed vodka-runtime/payload.zip
var vodkaPayload []byte

// vodkaCall routes the existing VODKA-style virtual filesystem to either the
// upstream runtime (XGameSave data trees) or the CNF GameSave adapter.
func vodkaCall(folder, backups string, request any, result any) error {
	if folder != "" {
		if root, err := cnfFolderRoot(folder); err == nil {
			return cnfVodkaCall(root, backups, request, result)
		}
	}
	return vodkaRuntimeCall(folder, backups, request, result)
}

func vodkaRuntimeCall(folder, backups string, request any, result any) error {
	input, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if len(input) > 40<<20 {
		return errors.New("VODKA 请求过大")
	}
	zr, err := zip.NewReader(bytes.NewReader(vodkaPayload), int64(len(vodkaPayload)))
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp("", "xcsave-vodka-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	if folder == "" {
		folder = temp
	}
	for _, f := range zr.File {
		if strings.ContainsAny(f.Name, `/\`) || f.UncompressedSize64 > 20<<20 {
			return errors.New("VODKA 运行库损坏")
		}
		src, e := f.Open()
		if e != nil {
			return e
		}
		data, e := io.ReadAll(src)
		src.Close()
		if e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(temp, f.Name), data, 0600); e != nil {
			return e
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	vm := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfigInterpreter().WithMemoryLimitPages(4096).WithCloseOnContextDone(true))
	defer vm.Close(context.Background())
	if _, err = wasi_snapshot_preview1.Instantiate(ctx, vm); err != nil {
		return err
	}
	if err = registerPortableByteOps(ctx, vm); err != nil {
		return err
	}
	fs := wazero.NewFSConfig()
	var roots []*os.Root
	defer func() {
		for _, r := range roots {
			r.Close()
		}
	}()
	for _, m := range []struct {
		dir, guest string
		readOnly   bool
	}{
		{temp, "/module", true}, {folder, "/saves", backups == ""},
	} {
		r, e := os.OpenRoot(m.dir)
		if e != nil {
			return e
		}
		roots = append(roots, r)
		fs = mountPortableRoot(fs, r, m.guest, m.readOnly)
	}
	if backups != "" {
		if err = os.MkdirAll(backups, 0700); err != nil {
			return err
		}
		r, e := os.OpenRoot(backups)
		if e != nil {
			return e
		}
		roots = append(roots, r)
		fs = mountPortableRoot(fs, r, "/backup", false)
	}
	code, err := os.ReadFile(filepath.Join(temp, "runtime.wasm"))
	if err != nil {
		return err
	}
	output, log := &cappedModuleOutput{limit: 48 << 20}, &cappedModuleOutput{limit: 16 << 10}
	_, err = vm.InstantiateWithConfig(ctx, code, wazero.NewModuleConfig().WithName("").WithArgs("vodka-files").WithFSConfig(fs).
		WithRandSource(rand.Reader).WithSysWalltime().WithSysNanotime().WithSysNanosleep().
		WithStdin(bytes.NewReader(input)).WithStdout(output).WithStderr(log))
	var exit *wasisys.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 0 {
		err = nil
	}
	if err != nil {
		return fmt.Errorf("VODKA 运行库执行失败：%w", err)
	}
	var reply struct {
		OK     bool            `json:"ok"`
		Error  string          `json:"error"`
		Code   string          `json:"code"`
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(output.Bytes(), &reply) != nil {
		return errors.New("VODKA 运行库没有返回有效结果")
	}
	if !reply.OK {
		return fmt.Errorf("%s：%s", reply.Code, reply.Error)
	}
	return json.Unmarshal(reply.Result, result)
}
