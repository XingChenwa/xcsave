// Package hosttest supplies synthetic workspace fixtures to native adapter tests.
package hosttest

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"xcsave/native-modules/editorhost"
)

func Setup(t *testing.T, s editorhost.Spec, b []byte) (editorhost.Config, string) {
	t.Helper()
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(base, "workspace")
	leaf := "save"
	if s.RequireDirectoryLeaf {
		leaf = s.Directory
	}
	folder := filepath.Join(root, "image-001", leaf)
	if e = os.MkdirAll(filepath.Join(folder, "sce_sys"), 0700); e != nil {
		t.Fatal(e)
	}
	m, _ := json.Marshal(map[string]any{"id": "fixture", "images": []map[string]any{{"prefix": "image-001", "leaf": leaf, "titleId": s.Titles[0]}}})
	write := func(path string, b []byte) {
		if e = os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	write(filepath.Join(root, "workspace.json"), m)
	write(filepath.Join(folder, "sce_sys", "param.sfo"), PSF(s.Titles[0], s.Directory))
	file := filepath.Join(folder, s.Filename)
	write(file, b)
	return editorhost.Config{ID: "fixture", Root: root, Private: filepath.Join(base, "private"), Platform: "ps5"}, file
}
func PSF(title, directory string) []byte {
	names := []string{"TITLE_ID", "CATEGORY", "SAVEDATA_DIRECTORY"}
	values := []string{title + "\x00", "sd\x00", directory + "\x00"}
	keys := []byte{}
	for _, s := range names {
		keys = append(keys, append([]byte(s), 0)...)
	}
	ks := 68
	ds := ks + len(keys)
	b := make([]byte, ds)
	copy(b, []byte{0, 'P', 'S', 'F'})
	le := binary.LittleEndian
	le.PutUint32(b[4:], 0x101)
	le.PutUint32(b[8:], uint32(ks))
	le.PutUint32(b[12:], uint32(ds))
	le.PutUint32(b[16:], 3)
	copy(b[ks:], keys)
	k, o := 0, 0
	for i, v := range values {
		r := b[20+i*16:]
		le.PutUint16(r, uint16(k))
		le.PutUint16(r[2:], 0x204)
		le.PutUint32(r[4:], uint32(len(v)))
		le.PutUint32(r[8:], uint32(len(v)))
		le.PutUint32(r[12:], uint32(o))
		b = append(b, []byte(v)...)
		k += len(names[i]) + 1
		o += len(v)
	}
	return b
}
func Call(t *testing.T, h *editorhost.Handler, path string, body any, want int) map[string]any {
	t.Helper()
	method := "GET"
	var raw []byte
	if body != nil {
		method = "POST"
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer secret")
	r.Header.Set("X-XCSAVE-Editor-Protocol", "2")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s status %d want %d: %s", path, w.Code, want, w.Body.String())
	}
	var result map[string]any
	if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil {
		t.Fatal(e)
	}
	return result
}
