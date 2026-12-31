package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type moonSessionKey struct{}
type moonReservation struct {
	SID       string `json:"sid"`
	Artifact  string `json:"artifact"`
	submitted bool
}

type moonPending struct {
	Reservation          moonReservation
	User, Batch          string
	Confirmed, Abandoned bool
}

func moonDigest(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }

func (m *moonService) pendingPath(batch string) string {
	return filepath.Join(m.dir, "moon-return-"+batch+".dat")
}
func (m *moonService) saveReturn(p moonPending) error {
	b, e := json.Marshal(p)
	if e != nil {
		return e
	}
	b, e = protectAccountSecret(b)
	if e != nil {
		return e
	}
	dest := m.pendingPath(p.Batch)
	tmp := dest + "." + saveKey() + ".tmp"
	defer os.Remove(tmp)
	if e = writeExclusive(tmp, b); e != nil {
		return e
	}
	return os.Rename(tmp, dest)
}

// Only return a receipt for a transfer acknowledged by the console. A
// failed request leaves a locally protected record to retry with this user.
func (m *moonService) settle(ctx context.Context, p moonPending) error {
	if p.User != m.status().Username {
		return errors.New("请先切回发起传输的 SaveNexus(CN) 账号")
	}
	path, want := "/slot/receipt", "sealed"
	if p.Abandoned && !p.Confirmed {
		path, want = "/slot/cancel", "released"
	} else if !p.Confirmed {
		return errors.New("主机尚未确认传输，保留预占记录")
	}
	var out struct{ State string }
	if e := m.post(ctx, path, p.Reservation, &out); e != nil {
		return e
	}
	if out.State != want {
		return errors.New("SaveNexus(CN) 尚未确认回执")
	}
	return os.Remove(m.pendingPath(p.Batch))
}

func (m *moonService) retryReceipts(ctx context.Context) error {
	entries, e := os.ReadDir(m.dir)
	if e != nil {
		return e
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "moon-return-") || !strings.HasSuffix(entry.Name(), ".dat") || !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(m.dir, entry.Name())
		b, e := os.ReadFile(path)
		if e != nil {
			continue
		}
		b, e = unprotectAccountSecret(b)
		if e != nil {
			continue
		}
		var p moonPending
		if json.Unmarshal(b, &p) != nil || len(p.Batch) != 64 || path != m.pendingPath(p.Batch) || p.User != m.status().Username {
			continue
		}
		if p.Confirmed || p.Abandoned {
			if e = m.settle(ctx, p); e != nil && p.Confirmed {
				return e
			}
		}
	}
	return nil
}
func (d *Desktop) RetryMoonReceipts() (logErr error) {
	defer d.logs.operation("service", "重试 SaveNexus(CN) 回执")(&logErr)
	c := d.garlic
	c.providerMu.Lock()
	defer c.providerMu.Unlock()
	if !c.moonEnabled.Load() || !c.status().SignedIn {
		return errors.New("请先连接 SaveNexus(CN)")
	}
	t := d.ps5transfer
	t.mu.Lock()
	active := t.uploadRun != nil
	t.mu.Unlock()
	if active {
		return errors.New("当前正在传回存档")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return c.moon.retryReceipts(ctx)
}

func (m *moonService) beginReturn(ctx context.Context, l ps5UploadLinkage, changed map[int]ps5UploadChangedImage, editedHash string) (*moonPending, error) {
	type file struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Hash    string `json:"hash"`
		Size    int64  `json:"size"`
	}
	files := []file{}
	var size int64
	names := map[string]bool{}
	version := time.Unix(l.Record.CreatedAt, 0).UTC().Format("20060102-150405")
	for _, img := range l.Images {
		if _, ok := changed[img.Index]; !ok {
			continue
		}
		if names[img.Leaf] || img.File.Size <= 0 || img.File.Size > (512<<20)-size {
			return nil, errors.New("SaveNexus(CN) 回传要求镜像名称唯一，合计不超过 512 MiB")
		}
		names[img.Leaf] = true
		size += img.File.Size
		digest := strings.ToLower(img.File.SHA256)
		if len(digest) != 64 {
			var e error
			digest, e = sha256PS5UploadFile(img.RawPath)
			if e != nil {
				return nil, e
			}
		}
		files = append(files, file{img.Leaf, version, digest, img.File.Size})
	}
	if len(files) != len(changed) || len(files) < 1 || len(files) > 64 {
		return nil, errors.New("SaveNexus(CN) 单次回传支持 1 至 64 个镜像")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	account := l.Account
	if account == "" {
		account = l.Record.Owner
	}
	meta, _ := json.Marshal(files)
	p := &moonPending{User: m.status().Username, Batch: moonDigest(l.Record.HostID + "|" + account + "|" + string(meta) + "|" + editedHash)}
	if e := m.retryReceipts(ctx); e != nil {
		return nil, fmt.Errorf("上次回执未确认：%w", e)
	}
	e := m.post(ctx, "/slot/begin", map[string]any{"device": moonDigest(l.Record.HostID), "account": moonDigest(account), "batch": p.Batch, "files": files}, &p.Reservation)
	if e != nil {
		return nil, e
	}
	if !moonUploadID.MatchString(p.Reservation.SID) || p.Reservation.Artifact == "" {
		return nil, errors.New("SaveNexus(CN) 返回了无效的预占信息")
	}
	if e = m.saveReturn(*p); e != nil {
		p.Abandoned = true
		_ = m.settle(ctx, *p)
		return nil, e
	}
	return p, nil
}
func (m *moonService) finishReturn(p *moonPending, confirmed bool) error {
	p.Confirmed = confirmed
	p.Abandoned = !confirmed && !p.Reservation.submitted
	if !confirmed && !p.Abandoned {
		return nil
	}
	err := m.saveReturn(*p)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if e := m.settle(ctx, *p); e != nil {
		return errors.Join(e, err)
	}
	return nil
}
