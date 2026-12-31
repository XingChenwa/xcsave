package burst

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

func psfFixture() []byte {
	names := []string{"TITLE_ID", "CATEGORY", "SAVEDATA_DIRECTORY"}
	values := []string{"CUSA11712\x00", "sd\x00", "savedata000\x00"}
	keys := []byte{}
	for _, s := range names {
		keys = append(keys, append([]byte(s), 0)...)
	}
	ks := 20 + 16*3
	ds := ks + len(keys)
	b := make([]byte, ds)
	copy(b, []byte{0, 'P', 'S', 'F'})
	le := binary.LittleEndian
	le.PutUint32(b[4:], 0x101)
	le.PutUint32(b[8:], uint32(ks))
	le.PutUint32(b[12:], uint32(ds))
	le.PutUint32(b[16:], 3)
	copy(b[ks:], keys)
	k, offset := 0, 0
	for i, v := range values {
		r := b[20+i*16:]
		le.PutUint16(r, uint16(k))
		le.PutUint16(r[2:], 0x204)
		le.PutUint32(r[4:], uint32(len(v)))
		le.PutUint32(r[8:], uint32(len(v)))
		le.PutUint32(r[12:], uint32(offset))
		b = append(b, []byte(v)...)
		k += len(names[i]) + 1
		offset += len(v)
	}
	return b
}
func setup(t *testing.T) (editorhost.Spec, editorhost.Config, string) {
	t.Helper()
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(base, "workspace")
	folder := filepath.Join(root, "image-001", "save")
	if e = os.MkdirAll(filepath.Join(folder, "sce_sys"), 0700); e != nil {
		t.Fatal(e)
	}
	manifest := map[string]any{"id": "fixture", "images": []map[string]any{{"prefix": "image-001", "leaf": "save", "titleId": "CUSA11712"}}}
	m, _ := json.Marshal(manifest)
	os.WriteFile(filepath.Join(root, "workspace.json"), m, 0600)
	os.WriteFile(filepath.Join(folder, "sce_sys", "param.sfo"), psfFixture(), 0600)
	file := filepath.Join(folder, "savedata.dat")
	os.WriteFile(file, fixture(), 0600)
	return Spec(), editorhost.Config{ID: "fixture", Root: root, Private: filepath.Join(base, "private"), Platform: "ps5"}, file
}
func call(t *testing.T, h *editorhost.Handler, path string, body any, want int) map[string]any {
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
func TestNativeWorkspaceActionUndoSaveReopen(t *testing.T) {
	s, c, file := setup(t)
	h := editorhost.New(s, c, "secret")
	catalog := call(t, h, "/xcsave/editor", nil, 200)
	state := catalog["state"].(map[string]any)
	rev := state["revision"]
	page := call(t, h, "/xcsave/editor/page?categoryId=growth&offset=0&limit=5", nil, 200)
	if page["total"] != float64(25) || len(page["rows"].([]any)) != 5 {
		t.Fatal(page)
	}
	body := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "growth", "offset": 0, "limit": 5}, "rowId": "rank35", "actionId": "max", "values": map[string]any{}}
	call(t, h, "/xcsave/editor/action", body, 400)
	body["rowId"] = "rank01"
	changed := call(t, h, "/xcsave/editor/action", body, 200)
	if changed["dirty"] != true {
		t.Fatal(changed)
	}
	call(t, h, "/xcsave/editor/action", body, 409)
	body["revision"] = changed["revision"]
	body["operation"] = "undo"
	undo := call(t, h, "/xcsave/editor/history", body, 200)
	if undo["dirty"] != false {
		t.Fatal(undo)
	}
	body["revision"] = undo["revision"]
	body["operation"] = "redo"
	redo := call(t, h, "/xcsave/editor/history", body, 200)
	body["revision"] = redo["revision"]
	saved := call(t, h, "/xcsave/editor/save", body, 200)
	if saved["dirty"] != false {
		t.Fatal(saved)
	}
	raw, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	g, e := Parse(raw)
	if e != nil || g.values["rank01"] != 50 || binary.LittleEndian.Uint32(g.raw[0x20:]) != 99999999 {
		t.Fatal(e)
	}
	backups, _ := filepath.Glob(filepath.Join(c.Private, "backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	b, _ := os.ReadFile(backups[0])
	if !bytes.Equal(b, fixture()) {
		t.Fatal("backup differs")
	}
	fresh := editorhost.New(s, c, "secret")
	p := call(t, fresh, "/xcsave/editor/page?categoryId=growth&limit=1", nil, 200)
	if p["total"] != float64(25) {
		t.Fatal(p)
	}
}
func TestNativeWorkspaceRejectsConcurrentChangeAndMetadataSwap(t *testing.T) {
	for _, which := range []string{"game", "sfo", "manifest", "symlink"} {
		t.Run(which, func(t *testing.T) {
			s, c, file := setup(t)
			h := editorhost.New(s, c, "secret")
			rev := call(t, h, "/xcsave/editor", nil, 200)["state"].(map[string]any)["revision"]
			p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "growth", "offset": 0, "limit": 5}, "rowId": "rank01", "actionId": "max", "values": map[string]any{}}
			result := call(t, h, "/xcsave/editor/action", p, 200)
			p["revision"] = result["revision"]
			switch which {
			case "game":
				b := fixture()
				b[0x100] = 7
				os.WriteFile(file, b, 0600)
			case "sfo":
				f := filepath.Join(filepath.Dir(file), "sce_sys", "param.sfo")
				b, _ := os.ReadFile(f)
				b[len(b)-1] = 1
				os.WriteFile(f, b, 0600)
			case "manifest":
				os.WriteFile(filepath.Join(c.Root, "workspace.json"), []byte("{}"), 0600)
			case "symlink":
				other := filepath.Join(filepath.Dir(c.Root), "outside.dat")
				os.WriteFile(other, fixture(), 0600)
				os.Remove(file)
				if e := os.Symlink(other, file); e != nil {
					t.Skip(e)
				}
			}
			call(t, h, "/xcsave/editor/save", p, 409)
			if b, _ := os.ReadFile(file); binary.LittleEndian.Uint32(b[0x20:]) == 99999999 {
				t.Fatal("refused write still changed source")
			}
		})
	}
}
func TestNativeHandlerRequiresTokenAndProtocol(t *testing.T) {
	s, c, _ := setup(t)
	h := editorhost.New(s, c, "secret")
	for _, token := range []string{"", "Bearer other"} {
		r := httptest.NewRequest("GET", "/xcsave/editor", nil)
		r.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
	r := httptest.NewRequest("GET", "/xcsave/editor", nil)
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}
