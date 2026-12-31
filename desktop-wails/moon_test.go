package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMoonUserAndJobs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	const sid = "012345678901234567890123456789ab"
	var renew, receipt, abandon, uploaded atomic.Int32
	chunks := map[int][]byte{}
	var chunksMu sync.Mutex
	var init struct {
		Size int64  `json:"total_size"`
		SHA  string `json:"sha256"`
		Type string `json:"content_type"`
	}
	var result bytes.Buffer
	zw := zip.NewWriter(&result)
	w, _ := zw.Create("sdimg_save/data.bin")
	w.Write([]byte("ok"))
	zw.Close()
	input := bytes.Repeat([]byte("test"), 524400)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/slot/") {
			if r.Header.Get("X-Worker-Key") != "renewed-demo-token" || r.Header.Get("Authorization") != "" {
				t.Error("bad worker credentials")
			}
			want := ""
			if strings.HasPrefix(p, moonJobs) {
				want = sid
			}
			if r.Header.Get("X-Moon-Session") != want {
				t.Error("bad reservation scope", p)
			}
		}
		switch p {
		case "/device/start":
			fmt.Fprint(w, `{"user_code":"AB123-CDE45","device_code":"private-example","interval":1,"expires_in":600}`)
		case "/device/token":
			fmt.Fprint(w, `{"state":"approved","token":"mock-account-token","expires_in":3600}`)
		case "/me":
			fmt.Fprint(w, `{"user":"test-user"}`)
		case "/renew":
			if r.Header.Get("Authorization") != "Bearer mock-account-token" {
				t.Error("renewal")
			}
			renew.Add(1)
			fmt.Fprint(w, `{"token":"renewed-demo-token","expires_in":3600}`)
		case "/slot/begin":
			var b struct {
				Device, Account, Batch string
				Files                  []struct{ Name, Hash string }
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil || len(b.Device) != 64 || len(b.Files) != 1 || b.Files[0].Name != "sdimg_save" || len(b.Files[0].Hash) != 64 {
				t.Error("manifest")
			}
			fmt.Fprintf(w, `{"sid":"%s","artifact":"example-artifact"}`, sid)
		case moonJobs + "/uploads/init":
			if json.NewDecoder(r.Body).Decode(&init) != nil {
				t.Error("init")
			}
			fmt.Fprintf(w, `{"upload_id":"%s","chunk_size":2097152}`, sid)
		case moonJobs + "/uploads/chunk/0", moonJobs + "/uploads/chunk/1":
			if r.URL.Query().Get("upload_id") != sid {
				t.Error("upload id")
			}
			index, _ := strconv.Atoi(strings.TrimPrefix(p, moonJobs+"/uploads/chunk/"))
			data, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			chunksMu.Lock()
			chunks[index] = data
			chunksMu.Unlock()
			uploaded.Add(1)
			fmt.Fprint(w, "{}")
		case moonJobs + "/uploads/complete":
			var encoded bytes.Buffer
			chunksMu.Lock()
			for i := 0; i < len(chunks); i++ {
				encoded.Write(chunks[i])
			}
			chunksMu.Unlock()
			if init.Size != int64(encoded.Len()) || moonDigest(encoded.String()) != init.SHA {
				t.Error("whole multipart digest")
			}
			_, params, _ := mime.ParseMediaType(init.Type)
			form, e := multipart.NewReader(&encoded, params["boundary"]).ReadForm(4 << 20)
			if e != nil || form.Value["operation"][0] != "decrypt" || form.Value["include_sce_sys"][0] != "true" || form.File["files"][0].Filename != "sdimg_save" || form.File["files"][0].Size != int64(len(input)) {
				t.Error("multipart")
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"job_id":"abc"}`)
		case moonJobs + "/abc":
			fmt.Fprint(w, `{"status":"done"}`)
		case moonJobs + "/abc/result":
			w.Write(result.Bytes())
		case "/slot/receipt":
			if receipt.Add(1) == 1 {
				w.WriteHeader(503)
				return
			}
			fmt.Fprint(w, `{"state":"sealed"}`)
		case "/slot/cancel":
			abandon.Add(1)
			fmt.Fprint(w, `{"state":"released"}`)
		case "/logout":
			fmt.Fprint(w, "{}")
		default:
			t.Error("unexpected API", p)
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	dir := t.TempDir()
	m := newMoonService(dir)
	m.base = api.URL
	c := &garlicClient{moon: m, openBrowser: func(u string) error {
		if u != moonOrigin+"/device#user_code=AB123-CDE45" {
			t.Error(u)
		}
		return nil
	}}
	c.moonEnabled.Store(true)
	start, e := m.start(ctx, c, true)
	if e != nil || start.Interval < 3 {
		t.Fatal(e)
	}
	m.next = 0
	auth, e := m.poll(ctx)
	if e != nil || auth.Account.Username != "test-user" || !newMoonService(dir).status().SignedIn {
		t.Fatal(auth, e)
	}
	m.account.RenewAt = time.Now().Unix() - 1
	l := ps5UploadLinkage{Account: "account", Record: ps5DownloadRecord{HostID: "console", CreatedAt: time.Now().Unix()}, Images: []ps5UploadImageLink{{Leaf: "sdimg_save", File: ps5DownloadFileRecord{SHA256: moonDigest("hi"), Size: 2}}}}
	changed := map[int]ps5UploadChangedImage{0: {}}
	p, e := m.beginReturn(ctx, l, changed, "first")
	if e != nil {
		t.Fatal(e)
	}
	if e = m.finishReturn(p, false); e != nil || abandon.Load() != 1 || receipt.Load() != 0 {
		t.Fatal("cancellation", e)
	}
	p, e = m.beginReturn(ctx, l, changed, "next")
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "sdimg_save")
	if e = os.WriteFile(path, input, 0600); e != nil {
		t.Fatal(e)
	}
	out := filepath.Join(dir, "result.zip")
	if e = c.decryptSaves(context.WithValue(ctx, moonSessionKey{}, &p.Reservation), []garlicJobFile{{Name: "sdimg_save", Path: path}}, out); e != nil {
		t.Fatal(e)
	}
	if e = m.finishReturn(p, true); e == nil {
		t.Fatal("lost pending receipt")
	}
	if e = m.retryReceipts(ctx); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(out); e != nil || !bytes.Equal(b, result.Bytes()) || renew.Load() != 1 || receipt.Load() != 2 || uploaded.Load() != 2 {
		t.Fatal("result, renewal, or retry")
	}
	if m.logout().SignedIn || newMoonService(dir).status().SignedIn {
		t.Fatal("logout")
	}
}
