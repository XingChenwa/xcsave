package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsave/modulehub"
	"xcsave/modulehub/saveshare"
)

type SaveSource struct {
	ExcludedSlots int               `json:"excludedSlots,omitempty"`
	Platform      string            `json:"platform,omitempty"`
	Slots         int               `json:"slots"`
	ID            string            `json:"id"`
	Title         string            `json:"title"`
	TitleID       string            `json:"titleId"`
	Progress      string            `json:"progress,omitempty"`
	Progresses    []string          `json:"progresses,omitempty"`
	Files         []string          `json:"files"`
	Size          int64             `json:"size"`
	FileProgress  map[string]string `json:"fileProgress,omitempty"`
	Encodings     map[string]string `json:"encodings,omitempty"`
}
type saveDrafts struct {
	mu   sync.Mutex
	key  string
	slot saveshare.Slot
}

func saveKey() string {
	var key [16]byte
	rand.Read(key[:])
	return hex.EncodeToString(key[:])
}

// Keep only one immutable preview in memory. No arbitrary path from the UI
// is accepted by the network or replacement commands.
func (s *saveDrafts) set(slot saveshare.Slot) SaveSource {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.key = saveKey()
	s.slot = slot
	var size int64
	encodings := make(map[string]string)
	fileProgress := make(map[string]string)
	for name, data := range slot.Files {
		size += int64(len(data))
		progress := slot.Progress
		if len(slot.Roots) > 0 {
			progress = ""
			for i, root := range slot.Roots {
				if strings.HasPrefix(name, root+"/") && i < len(slot.Progresses) {
					progress = slot.Progresses[i]
					break
				}
			}
		}
		progress = saveshare.WithStoryPercent(slot.TitleID, progress, data)
		if progress != "" {
			fileProgress[name] = progress
		}
		if encoding := replacementEncoding(data); encoding != "" {
			encodings[name] = encoding
		}
	}
	progresses := append([]string(nil), slot.Progresses...)
	if len(progresses) == 0 && slot.Progress != "" {
		progresses = []string{slot.Progress}
	}
	return SaveSource{ExcludedSlots: slot.Excluded, Platform: slot.Platform, Slots: slot.Count(), ID: s.key, Title: slot.Title, TitleID: slot.TitleID, Progress: slot.Progress, Progresses: progresses, Files: slot.Names(), Size: size, Encodings: encodings, FileProgress: fileProgress}
}
func (s *saveDrafts) get(key string) (saveshare.Slot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key == "" || s.key != key {
		return saveshare.Slot{}, errors.New("预览已失效，请重新选择文件")
	}
	return s.slot, nil
}
func (d *Desktop) CloseSaveSource(key string) {
	d.shares.mu.Lock()
	defer d.shares.mu.Unlock()
	if key == d.shares.key {
		d.shares.key = ""
		d.shares.slot = saveshare.Slot{}
	}
}
func (d *Desktop) PickSaveSource(folder bool) (string, error) {
	return application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{Title: "选择存档", CanChooseFiles: !folder, CanChooseDirectories: folder}).PromptForSingleSelection()
}
func (d *Desktop) InspectSaveSource(name string, allowRaw bool) (logResult SaveSource, logErr error) {
	defer d.logs.operation("library", "读取导入文件")(&logErr)
	st, e := os.Lstat(name)
	if e != nil {
		return SaveSource{}, e
	}
	var slot saveshare.Slot
	switch {
	case st.IsDir():
		root, err := os.OpenRoot(name)
		if err != nil {
			return SaveSource{}, err
		}
		defer root.Close()
		var recognised bool
		slot, recognised, e = readPCSourceDir(root)
		if !recognised && e == nil {
			slot, e = saveshare.ReadLocalDir(root.FS())
		}
	case !st.Mode().IsRegular() || st.Size() > saveshare.ZipLimit:
		return SaveSource{}, errors.New("请选择 64 MB 以内的已解密存档")
	default:
		f, err := os.Open(name)
		if err != nil {
			return SaveSource{}, err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, saveshare.ZipLimit+1))
		if err != nil {
			return SaveSource{}, err
		}
		if strings.EqualFold(filepath.Ext(name), ".zip") {
			var recognised bool
			slot, recognised, e = readPCSourceZIP(b)
			if !recognised && e == nil {
				slot, e = saveshare.ReadLocalZip(b)
			}
		} else if strings.EqualFold(filepath.Ext(name), ".asav") {
			slot, e = pcSourceASAV(b)
		} else if allowRaw {
			n := filepath.Base(name)
			e = saveshare.Payload(n, b)
			slot = saveshare.Slot{Files: map[string][]byte{n: b}}
			if e == nil {
				inspectRawSaveProgress(name, b, &slot)
			}
		} else {
			return SaveSource{}, errors.New("请用含 param.sfo 的 ZIP 或文件夹提交，单文件仅可用于本地替换")
		}
	}
	if e != nil {
		return SaveSource{}, e
	}
	slot, e = unwrapGTAStory(slot)
	if e != nil {
		return SaveSource{}, e
	}
	if e = validatePCSource(slot); e != nil {
		return SaveSource{}, e
	}
	return d.shares.set(slot), nil
}
func (d *Desktop) saveRequest(method, path, ctype string, body io.Reader, out any) error {
	auth := d.accountAuthorization()
	if auth == "" && !(method == http.MethodGet && path == "") {
		return errors.New("请先登录")
	}
	req, e := http.NewRequest(method, modulehub.APIBase(d.account.baseURL)+"/saves"+path, body)
	if e != nil {
		return e
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	req.Header.Set("User-Agent", "xcsaveps5/"+betaVersion)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	client := *d.account.httpClient
	client.Timeout = 3 * time.Minute
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized && auth != "" {
		d.expireAuthorization(auth)
		return errors.New("登录已过期，请重新登录")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var msg struct{ Error string }
		json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&msg)
		if msg.Error != "" {
			return errors.New(msg.Error)
		}
		return fmt.Errorf("存档服务请求失败 (%d)", res.StatusCode)
	}
	if b, ok := out.(*[]byte); ok {
		*b, e = io.ReadAll(io.LimitReader(res.Body, saveshare.ZipLimit+1))
		return e
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out)
}
func (d *Desktop) SharedSaves(mine bool) ([]saveshare.Item, error) {
	path := ""
	if mine {
		path = "?mine=1"
	}
	var list []saveshare.Item
	e := d.saveRequest("GET", path, "", nil, &list)
	return list, e
}
func (d *Desktop) SubmitSave(key, desc, tags, gameVersion, region, previous, preview string) (saveshare.Item, error) {
	var out saveshare.Item
	slot, e := d.shares.get(key)
	if e != nil {
		return out, e
	}
	if slot.TitleID == "" {
		return out, errors.New("分享需要有效的 PS5 游戏信息或受支持的 PC 存档")
	}
	packed, e := slot.Pack()
	if e != nil {
		return out, e
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if e = w.WriteField("description", strings.TrimSpace(desc)); e != nil {
		return out, e
	}
	for k, v := range map[string]string{"tags": tags, "gameVersion": gameVersion, "region": region, "previous": previous, "preview": preview} {
		if e = w.WriteField(k, v); e != nil {
			return out, e
		}
	}
	f, e := w.CreateFormFile("save", "save.zip")
	if e != nil {
		return out, e
	}
	if _, e = f.Write(packed); e != nil {
		return out, e
	}
	if e = w.Close(); e != nil {
		return out, e
	}
	e = d.saveRequest("POST", "", w.FormDataContentType(), &body, &out)
	return out, e
}

var shareID = regexp.MustCompile("^[a-f0-9]{48}$")

func (d *Desktop) DeleteSharedSave(id string) error {
	if !shareID.MatchString(id) {
		return errors.New("无效的分享编号")
	}
	return d.saveRequest("DELETE", "/"+id, "", nil, nil)
}
func (d *Desktop) DownloadSharedSave(id, digest string) (logResult SaveSource, logErr error) {
	defer d.logs.operation("library", "下载社区存档")(&logErr)
	if !shareID.MatchString(id) {
		return SaveSource{}, errors.New("无效的分享编号")
	}
	if d.accountAuthorization() == "" {
		return SaveSource{}, errors.New("请先登录")
	}
	data, e := d.downloadSharedBody(id)
	if e != nil {
		return SaveSource{}, e
	}
	if saveshare.Digest(data) != digest {
		return SaveSource{}, errors.New("下载文件校验失败，请刷新后重试")
	}
	slot, e := saveshare.ReadLocalZip(data)
	if e != nil {
		return SaveSource{}, e
	}
	slot, e = unwrapGTAStory(slot)
	if e != nil {
		return SaveSource{}, e
	}
	_ = d.SaveExperience(id, 2)
	if e = validatePCSource(slot); e != nil {
		return SaveSource{}, e
	}
	return d.shares.set(slot), nil
}
func (d *Desktop) downloadSharedBody(id string) ([]byte, error) {
	dir, e := os.MkdirTemp("", "xcsave-share-")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(dir)
	auth := d.accountAuthorization()
	var reported sync.Mutex
	var last int64
	_, _, e = modulehub.Download(context.Background(), modulehub.APIBase(d.account.baseURL)+"/saves/"+id+"/download", filepath.Join(dir, "save.zip"), modulehub.FetchOptions{
		Authorization: auth,
		AllowHTTP:     strings.HasPrefix(d.account.baseURL, "http://"),
		Limit:         saveshare.ZipLimit,
		Progress: func(done, total int64) {
			reported.Lock()
			if done != total && last != 0 && done-last < 256<<10 {
				reported.Unlock()
				return
			}
			last = done
			reported.Unlock()
			if app := application.Get(); app != nil {
				app.Event.Emit("share-download", map[string]any{"id": id, "done": done, "total": total})
			}
		},
	})
	if errors.Is(e, modulehub.ErrSignInRequired) {
		d.expireAuthorization(auth)
	}
	if e != nil {
		return nil, e
	}
	return os.ReadFile(filepath.Join(dir, "save.zip"))
}
func (d *Desktop) ExportSaveSource(key string) (string, error) {
	slot, e := d.shares.get(key)
	if e != nil {
		return "", e
	}
	if slot.TitleID == "" {
		return "", errors.New("缺少游戏信息")
	}
	b, e := slot.Pack()
	if e != nil {
		return "", e
	}
	name, e := application.Get().Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{Title: "保存分享副本", Filename: slot.TitleID + "-save.zip"}).PromptForSingleSelection()
	if name == "" || e != nil {
		return "", e
	}
	if !strings.HasSuffix(strings.ToLower(name), ".zip") {
		name += ".zip"
	}
	e = writeExclusive(name, b)
	return name, e
}
func writeExclusive(name string, b []byte) error {
	f, e := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		os.Remove(name)
	}
	return e
}

// SharedSavesPage loads only ten community entries, with filtering on the server.
func (d *Desktop) SharedSavesPage(mine bool, page int, filters string) (saveshare.Page, error) {
	var out saveshare.Page
	if page < 1 || page > 1000000 {
		return out, errors.New("分页页码无效")
	}
	query, err := url.ParseQuery(filters)
	if err != nil {
		return out, err
	}
	query.Set("page", fmt.Sprint(page))
	query.Del("mine")
	if mine {
		query.Set("mine", "1")
	}
	err = d.saveRequest("GET", "?"+query.Encode(), "", nil, &out)
	return out, err
}
