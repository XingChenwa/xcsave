package main

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"xcsavebeta/sfo"
)

type PS5ReplacementIdentity struct {
	Account   string `json:"account"`
	Source    string `json:"source"`
	HostName  string `json:"hostName"`
	UserName  string `json:"userName"`
	LocalOnly bool   `json:"localOnly"`
}

func targetAccountHex(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if !ps5UploadAccountRE.MatchString(value) || value == "0000000000000000" {
		return "", errors.New("请填写目标 PSN 账号的 16 位十六进制 ID，不能填写昵称或 PS5 本地用户 ID")
	}
	return value, nil
}

func optionalTargetAccountHex(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	return targetAccountHex(value)
}

func directImportAccount(downloadDir, owner, filled string) (string, error) {
	want, err := optionalTargetAccountHex(filled)
	if err != nil {
		return "", err
	}
	if account, metaErr := metadataAccount(filepath.Join(downloadDir, "metadata.db"), owner); metaErr == nil && account != "" {
		if want != "" && want != account {
			return "", errors.New("填写的 PSN ID 与目标 PS5 用户不一致，请重新选择目标用户")
		}
		return account, nil
	}
	return want, nil
}

func replacementRecord(m RawWorkspaceManifest) (ps5DownloadRecord, error) {
	var record ps5DownloadRecord
	if m.LocalOnly {
		return record, errors.New("请先选择「导入到自己的 PS5」，连接主机并选择目标用户")
	}
	b, err := os.ReadFile(filepath.Join(m.DownloadDir, "download.json"))
	if err != nil {
		return record, err
	}
	if err = json.Unmarshal(b, &record); err != nil {
		return record, err
	}
	if record.LocalOnly || record.Owner != m.Owner || record.HostID != m.HostID || !ps5UploadOwnerRE.MatchString(record.Owner) {
		return record, errors.New("目标主机或用户与备份记录不一致，请重新读取 PS5")
	}
	return record, nil
}

func metadataAccount(path, owner string) (string, error) {
	id, err := strconv.ParseUint(owner, 16, 32)
	if err != nil {
		return "", err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	uri := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(absolute), "/")}
	db, err := sql.Open("sqlite", uri.String()+"?mode=ro")
	if err != nil {
		return "", err
	}
	defer db.Close()
	var account sql.NullInt64
	rows, err := db.Query("SELECT account_id FROM user_info_tbl WHERE (user_id & 4294967295) = ?", int64(id))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		if err = rows.Scan(&account); err != nil {
			return "", err
		}
		count++
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	if count != 1 {
		return "", errors.New("目标用户不唯一或不存在")
	}
	if !account.Valid || account.Int64 == 0 {
		return "", nil
	}
	return fmt.Sprintf("%016x", uint64(account.Int64)), nil
}

func (d *Desktop) PS5ReplacementIdentity(workspaceID string) (PS5ReplacementIdentity, error) {
	m, err := d.ps5transfer.rawWorkspaceByID(workspaceID)
	if err != nil {
		return PS5ReplacementIdentity{}, err
	}
	return replacementIdentity(m)
}

func replacementIdentity(m RawWorkspaceManifest) (PS5ReplacementIdentity, error) {
	info := PS5ReplacementIdentity{HostName: m.HostName, UserName: m.OwnerName, LocalOnly: m.LocalOnly}
	if m.LocalOnly {
		if account, e := targetAccountHex(m.TargetAccount); e == nil {
			info.Account, info.Source = account, "本次确认的目标账号"
		}
		return info, nil
	}
	record, err := replacementRecord(m)
	if err != nil {
		return info, err
	}
	paths := []string{filepath.Join(m.DownloadDir, "metadata.db")}
	if name, ok := safePS5UploadJoin(m.DownloadDir, record.Metadata); ok {
		paths = append([]string{name}, paths...)
	}
	for _, name := range paths {
		if account, e := metadataAccount(name, record.Owner); e == nil && account != "" {
			info.Account, info.Source = account, "PS5 用户目录"
			return info, nil
		}
	}
	if account, e := targetAccountHex(m.TargetAccount); e == nil {
		info.Account, info.Source = account, "本次确认的目标账号"
		return info, nil
	}
	root, err := os.OpenRoot(m.WorkspaceDir)
	if err != nil {
		return info, err
	}
	defer root.Close()
	var detected string
	for _, image := range m.Images {
		if image.Prefix != fmt.Sprintf("image-%03d", image.Index) || image.Leaf == "" || image.Leaf == "." || image.Leaf == ".." || image.Leaf != filepath.Base(image.Leaf) {
			return info, errors.New("工作区路径无效")
		}
		raw, e := root.ReadFile(image.Prefix + "/" + image.Leaf + "/sce_sys/param.sfo")
		if e != nil {
			continue
		}
		parsed, e := sfo.Parse(raw)
		if e != nil {
			continue
		}
		account := parsed.Bytes("ACCOUNT_ID")
		if len(account) != 8 || binary.LittleEndian.Uint64(account) == 0 {
			continue
		}
		value := fmt.Sprintf("%016x", binary.LittleEndian.Uint64(account))
		if detected != "" && detected != value {
			return info, nil
		}
		detected = value
	}
	if detected != "" {
		info.Account, info.Source = detected, "目标备份的 param.sfo"
	}
	return info, nil
}

func sfoUTF8Field(previous sfo.Field, value string) sfo.Field {
	raw := []byte(value)
	length := int32(len(raw) + 1)
	maxLength := previous.MaxLength
	if maxLength < length {
		maxLength = length
	}
	format := previous.Format
	if format == 0 {
		format = 0x0204
	}
	return sfo.Field{Format: format, Length: length, MaxLength: maxLength, Value: raw}
}

func rebuildSFO(raw []byte, parsed *sfo.File) ([]byte, error) {
	keys := make([]string, 0, len(parsed.Fields))
	for key := range parsed.Fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var keyTable, dataTable bytes.Buffer
	index := make([]byte, len(keys)*16)
	for i, key := range keys {
		f := parsed.Fields[key]
		if keyTable.Len() > 65535 || f.Length < 0 || f.MaxLength < f.Length || f.MaxLength > 1<<20 {
			return nil, errors.New("param.sfo 字段大小无效")
		}
		row := index[i*16:]
		binary.LittleEndian.PutUint16(row, uint16(keyTable.Len()))
		binary.LittleEndian.PutUint16(row[2:], f.Format)
		binary.LittleEndian.PutUint32(row[4:], uint32(f.Length))
		binary.LittleEndian.PutUint32(row[8:], uint32(f.MaxLength))
		binary.LittleEndian.PutUint32(row[12:], uint32(dataTable.Len()))
		keyTable.WriteString(key)
		keyTable.WriteByte(0)
		allocated := make([]byte, int(f.MaxLength))
		copy(allocated, f.Value)
		dataTable.Write(allocated)
		for dataTable.Len()%4 != 0 {
			dataTable.WriteByte(0)
		}
		if dataTable.Len() > 1<<20 {
			return nil, errors.New("param.sfo 文件过大")
		}
	}
	keyOffset := 20 + len(index)
	dataOffset := (keyOffset + keyTable.Len() + 3) &^ 3
	out := make([]byte, dataOffset+dataTable.Len())
	copy(out[:8], raw[:8])
	binary.LittleEndian.PutUint32(out[8:], uint32(keyOffset))
	binary.LittleEndian.PutUint32(out[12:], uint32(dataOffset))
	binary.LittleEndian.PutUint32(out[16:], uint32(len(keys)))
	copy(out[20:], index)
	copy(out[keyOffset:], keyTable.Bytes())
	copy(out[dataOffset:], dataTable.Bytes())
	_, err := sfo.Parse(out)
	return out, err
}

// Rebuild the PSF table while preserving all target fields and allocations.
// The source share's sanitized SFO is never used as the target identity.
func sfoWithTargetAccount(raw []byte, account string) ([]byte, error) {
	return sfoWithIdentity(raw, "", account)
}

func sfoWithIdentity(raw []byte, titleID, account string) ([]byte, error) {
	parsed, err := sfo.Parse(raw)
	if err != nil {
		return nil, err
	}
	changed := false
	if titleID = strings.ToUpper(strings.TrimSpace(titleID)); titleID != "" && parsed.TitleID() != titleID {
		parsed.Fields["TITLE_ID"] = sfoUTF8Field(parsed.Fields["TITLE_ID"], titleID)
		changed = true
	}
	if account != "" {
		value, e := targetAccountHex(account)
		if e != nil {
			return nil, e
		}
		id, _ := strconv.ParseUint(value, 16, 64)
		previous := parsed.Bytes("ACCOUNT_ID")
		if len(previous) != 8 || (binary.LittleEndian.Uint64(previous) != id && binary.BigEndian.Uint64(previous) != id) {
			data := make([]byte, 8)
			binary.LittleEndian.PutUint64(data, id)
			parsed.Fields["ACCOUNT_ID"] = sfo.Field{Format: 4, Length: 8, MaxLength: 8, Value: data}
			changed = true
		}
	}
	if !changed {
		return raw, nil
	}
	return rebuildSFO(raw, parsed)
}

func (d *Desktop) SetPS5ReplacementAccount(workspaceID, account string) (string, error) {
	account, err := targetAccountHex(account)
	if err != nil {
		return "", err
	}
	return d.changeWorkspace(workspaceID, "确认目标 PSN 账号", func(m RawWorkspaceManifest) (string, error) {
		if !m.LocalOnly {
			if _, err := replacementRecord(m); err != nil {
				return "", err
			}
			identity, err := replacementIdentity(m)
			if err != nil {
				return "", err
			}
			if identity.Account != "" && identity.Account != account && identity.Source != "本次确认的目标账号" {
				return "", errors.New("填写的 PSN ID 与目标 PS5 用户不一致，请重新选择目标用户")
			}
		}
		root, err := os.OpenRoot(m.WorkspaceDir)
		if err != nil {
			return "", err
		}
		defer root.Close()
		type edit struct {
			name      string
			old, data []byte
		}
		var edits []edit
		for imageIndex, image := range m.Images {
			if image.Prefix != fmt.Sprintf("image-%03d", image.Index) || image.Leaf == "" || image.Leaf == "." || image.Leaf == ".." || image.Leaf != filepath.Base(image.Leaf) {
				return "", errors.New("工作区路径无效")
			}
			name := image.Prefix + "/" + image.Leaf + "/sce_sys/param.sfo"
			raw, e := root.ReadFile(name)
			if e != nil {
				return "", e
			}
			data, e := sfoWithTargetAccount(raw, account)
			if e != nil {
				return "", e
			}
			parsed, _ := sfo.Parse(data)
			m.Images[imageIndex].Account = parsed.AccountID()
			edits = append(edits, edit{name, raw, data})
		}
		old, err := root.ReadFile(rawWorkspaceManifestName)
		if err != nil {
			return "", err
		}
		m.TargetAccount = account
		data, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			return "", err
		}
		edits = append(edits, edit{rawWorkspaceManifestName, old, data})
		for i, x := range edits {
			now, e := root.ReadFile(x.name)
			if e == nil && !bytes.Equal(now, x.old) {
				e = errors.New("目标文件已变化，请重新预览")
			}
			tmp := x.name + "." + saveKey() + ".tmp"
			if e == nil {
				e = root.WriteFile(tmp, x.data, 0600)
			}
			if e == nil {
				e = root.Rename(tmp, x.name)
			}
			_ = root.Remove(tmp)
			if e != nil {
				for j := i - 1; j >= 0; j-- {
					y := edits[j]
					_ = root.WriteFile(y.name, y.old, 0600)
				}
				return "", fmt.Errorf("无法保存目标账号，已保留替换前快照：%w", e)
			}
		}
		return "目标 PSN 账号已确认", nil
	})
}

// Missing account IDs are completed in a separate working DB only; original
// download metadata and other users are never rewritten.
func metadataWithTargetAccount(source, dest, owner, account string) (string, error) {
	want, err := targetAccountHex(account)
	if err != nil {
		return "", err
	}
	actual, err := metadataAccount(source, owner)
	if err != nil {
		return "", err
	}
	if actual != "" {
		if actual != want {
			return "", errors.New("目标 PSN ID 与 PS5 目录不一致")
		}
		return source, nil
	}
	raw, err := os.ReadFile(source)
	if err != nil {
		return "", err
	}
	if err = writePS5UploadFileAtomic(dest, raw, 0600); err != nil {
		return "", err
	}
	db, err := sql.Open("sqlite", dest)
	if err != nil {
		return "", err
	}
	id, _ := strconv.ParseUint(owner, 16, 32)
	value, _ := strconv.ParseUint(want, 16, 64)
	_, err = db.Exec("UPDATE user_info_tbl SET account_id = ? WHERE (user_id & 4294967295) = ? AND (account_id IS NULL OR account_id = 0)", int64(value), int64(id))
	closeErr := db.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	return dest, nil
}
