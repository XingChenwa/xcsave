// Package ps5mock is a local test fixture, never an application dependency.
// It uses the existing PS5 channel API and synthetic engine fixtures only.
package ps5mock

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
	"xcsavebeta/sfo"
)

const Owner = "126a48d9"
const EntryID = 7
const HostID = "aabbccddeeff"
const Firmware = "14220000"
const opaqueMarker = "XCSAVE-PS5-MOCK-ONLY\x00"

type Fixture struct {
	Leaf, TitleID, AccountID        string
	Files                           map[string][]byte
	PlainZIP, OpaqueImage, Metadata []byte
}

func LoadFixture(path, directory string) (*Fixture, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	f := &Fixture{Files: map[string][]byte{}}
	for _, member := range z.File {
		parts := strings.SplitN(member.Name, "/", 3)
		if len(parts) != 3 || parts[0] != "image-000" || member.FileInfo().IsDir() {
			continue
		}
		if f.Leaf == "" {
			f.Leaf = parts[1]
		}
		if parts[1] != f.Leaf || member.UncompressedSize64 > 16<<20 {
			return nil, errors.New("only the known single-image synthetic fixture is accepted")
		}
		r, e := member.Open()
		if e != nil {
			return nil, e
		}
		data, e := io.ReadAll(io.LimitReader(r, 16<<20+1))
		r.Close()
		if e != nil || len(data) > 16<<20 {
			return nil, errors.New("synthetic member is too large")
		}
		f.Files[parts[2]] = data
	}
	meta, err := sfo.Parse(f.Files["sce_sys/param.sfo"])
	if err != nil && filepath.Base(path) == "gta6-standard-editor-synthetic-workspace.zip" && f.Leaf == "sdimg_TEST" {
		// The original editor-only synthetic fixture omits allocated SFO padding.
		// Supply a complete synthetic container for the stricter shared import
		// parser; the game payload remains the existing root-owned fixture.
		f.Files["sce_sys/param.sfo"] = syntheticSFO()
		meta, err = sfo.Parse(f.Files["sce_sys/param.sfo"])
	}
	if err != nil {
		return nil, err
	}
	f.TitleID, f.AccountID = meta.TitleID(), meta.AccountID()
	if f.TitleID == "" || f.AccountID == "" {
		return nil, errors.New("synthetic SFO has no title/account")
	}
	f.PlainZIP, err = zipMembers(f.Leaf, f.Files)
	if err != nil {
		return nil, err
	}
	f.OpaqueImage = append([]byte(opaqueMarker), f.PlainZIP...)
	f.Metadata, err = f.metadata(directory)
	return f, err
}

func syntheticSFO() []byte {
	type field struct {
		key    string
		format uint16
		value  []byte
	}
	fields := []field{{"TITLE", 0x0204, []byte("Synthetic PS5 fixture\x00")}, {"TITLE_ID", 0x0204, []byte("PPSA01547\x00")}, {"ACCOUNT_ID", 0x0004, []byte{1, 2, 3, 4, 5, 6, 7, 8}}, {"SUBTITLE", 0x0204, []byte("Synthetic only\x00")}}
	keys := []byte{}
	data := []byte{}
	entries := make([]byte, 16*len(fields))
	for i, f := range fields {
		at := entries[i*16:]
		binary.LittleEndian.PutUint16(at, uint16(len(keys)))
		binary.LittleEndian.PutUint16(at[2:], f.format)
		binary.LittleEndian.PutUint32(at[4:], uint32(len(f.value)))
		binary.LittleEndian.PutUint32(at[8:], uint32(len(f.value)))
		binary.LittleEndian.PutUint32(at[12:], uint32(len(data)))
		keys = append(keys, append([]byte(f.key), 0)...)
		data = append(data, f.value...)
	}
	raw := make([]byte, 20)
	binary.LittleEndian.PutUint32(raw, 0x46535000)
	binary.LittleEndian.PutUint32(raw[4:], 0x101)
	binary.LittleEndian.PutUint32(raw[8:], uint32(20+len(entries)))
	binary.LittleEndian.PutUint32(raw[12:], uint32(20+len(entries)+len(keys)))
	binary.LittleEndian.PutUint32(raw[16:], uint32(len(fields)))
	raw = append(raw, entries...)
	raw = append(raw, keys...)
	return append(raw, data...)
}

func zipMembers(prefix string, members map[string][]byte) ([]byte, error) {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	names := []string{}
	for name := range members {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		w, err := z.Create(strings.Trim(prefix+"/"+name, "/"))
		if err != nil {
			return nil, err
		}
		if _, err = w.Write(members[name]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (f *Fixture) RemotePath() string {
	return "/user/home/" + Owner + "/savedata_prospero/" + f.TitleID + "/"
}

func (f *Fixture) metadata(directory string) ([]byte, error) {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(directory, "synthetic-metadata.db")
	_ = os.Remove(path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	statements := []string{
		`CREATE TABLE user_info_tbl(user_id INTEGER,user_name TEXT,trophy_sync INTEGER,account_id INTEGER,login_id TEXT,online_id TEXT,avatar TEXT,npenv TEXT,online_user INTEGER,target_owner INTEGER,target_user_id INTEGER,uuid TEXT,savedata_auto_upload INTEGER,savedata_auto_sync INTEGER)`,
		`CREATE TABLE dir_entry_info_tbl(id INTEGER,path TEXT,partition INTEGER,target_type INTEGER,target_subtype INTEGER,title_id TEXT,content_id TEXT,actual_size INTEGER,transfer_size INTEGER,required_size INTEGER,required_zone_size INTEGER)`,
		`CREATE TABLE users_savedata_tbl(user_id INTEGER,title_id TEXT,path_to_title_id TEXT,size INTEGER,bu_size INTEGER,format_type INTEGER,upload_setting INTEGER,already_exists INTEGER,last_modified_time INTEGER,title_name TEXT)`,
		`CREATE TABLE app_info_tbl(title_id TEXT,title_name TEXT)`,
		`CREATE TABLE app_service_ac_tbl(id INTEGER)`,
		`CREATE TABLE app_service_fgc_tbl(id INTEGER)`,
		`CREATE TABLE capture_info_tbl(id INTEGER)`,
		`CREATE TABLE device_info_tbl(id INTEGER)`,
	}
	for _, statement := range statements {
		if _, err = db.Exec(statement); err != nil {
			return nil, err
		}
	}
	owner, _ := strconv.ParseUint(Owner, 16, 32)
	account, err := strconv.ParseUint(f.AccountID, 16, 64)
	if err != nil {
		return nil, err
	}
	if _, err = db.Exec(`INSERT INTO user_info_tbl VALUES(?, 'Synthetic fixture',0,?,'fixture@example.invalid','fixture',NULL,'np',0,0,0,'synthetic',0,0)`, int64(owner), int64(account)); err != nil {
		return nil, err
	}
	size := len(f.OpaqueImage) + len(f.Files["sce_sys/param.sfo"])
	if _, err = db.Exec(`INSERT INTO dir_entry_info_tbl VALUES(?,?,?,?,?,?,?,?,?,?,?)`, EntryID, f.RemotePath(), 0, 3, 0, f.TitleID, "", size, size, size, size); err != nil {
		return nil, err
	}
	if _, err = db.Exec(`INSERT INTO users_savedata_tbl VALUES(?,?,?,?,?,0,0,0,0,?)`, int64(owner), f.TitleID, f.TitleID, size, size, "Synthetic PS5 fixture"); err != nil {
		return nil, err
	}
	if err = db.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func fileHeader(final bool, name string, size int64) []byte {
	out := make([]byte, 1304)
	binary.LittleEndian.PutUint32(out[0:4], 0x35504647)
	binary.LittleEndian.PutUint32(out[4:8], EntryID)
	if final {
		out[274] = 1
		return out
	}
	binary.LittleEndian.PutUint64(out[240:248], uint64(size))
	copy(out[276:1300], []byte(name))
	return out
}

func unwrapOpaque(data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte(opaqueMarker)) {
		return nil, fmt.Errorf("test-only service refused nonfixture opaque image")
	}
	return data[len(opaqueMarker):], nil
}
