package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

var nativeFixtureImage struct {
	sync.Once
	data []byte
	err  error
}

func nativeFixtureExecutable(t testing.TB) []byte {
	t.Helper()
	nativeFixtureImage.Do(func() {
		path, err := os.Executable()
		if err != nil {
			nativeFixtureImage.err = err
			return
		}
		nativeFixtureImage.data, nativeFixtureImage.err = os.ReadFile(path)
	})
	if nativeFixtureImage.err != nil {
		t.Fatal(nativeFixtureImage.err)
	}
	return nativeFixtureImage.data
}
func nativeFixtureCommand() string {
	if runtime.GOOS == "windows" {
		return "bin/native-fixture.exe"
	}
	return "bin/native-fixture"
}

// This compiled test executable is a real host binary. It has no interpreter
// dependency and only acts as a module when launched with this explicit marker.
func TestNativeFixtureProcess(t *testing.T) {
	if os.Getenv("XCSAVE_NATIVE_FIXTURE") != "1" {
		return
	}
	if err := os.WriteFile("bridge-url.txt", []byte(os.Getenv("XCSAVE_BRIDGE_URL")), 0600); err != nil {
		t.Fatal(err)
	}
	location := os.Getenv("XCSAVE_WORKSPACE_PLATFORM") + " " + os.Getenv("XCSAVE_WORKSPACE_TITLE_ID") + " " + os.Getenv("XCSAVE_WORKSPACE_PATH")
	if err := os.WriteFile("location.txt", []byte(location), 0600); err != nil {
		t.Fatal(err)
	}
	for {
		time.Sleep(time.Hour)
	}
}
func writeNativeFixture(t testing.TB, dir string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(nativeFixtureCommand()))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nativeFixtureExecutable(t), 0700); err != nil {
		t.Fatal(err)
	}
}
