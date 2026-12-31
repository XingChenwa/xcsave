package consolecore

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

func columns(db *sql.DB, table string) ([]string, error) {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id, notnull, pk int
		var name, kind string
		var defaultValue any
		if err = rows.Scan(&id, &name, &kind, &notnull, &defaultValue, &pk); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}
func tableExists(db *sql.DB, table string) (bool, error) {
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&count)
	return count > 0, err
}
func readLogin(path string, owner uint64) string {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return ""
	}
	defer db.Close()
	var login sql.NullString
	_ = db.QueryRow("SELECT login_id FROM user_info_tbl WHERE (user_id & 4294967295)=?", int64(owner)).Scan(&login)
	return login.String
}

// inspectMetadata retains the established return checks against the immutable
// console catalogue. Account identity comes from this catalogue, not from a
// provider response or a client-supplied account field.
func inspectMetadata(path string, r record, totals map[int64]int64, filtered bool) (string, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return "", err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	owner, err := strconv.ParseUint(r.Backup.Owner, 16, 32)
	if err != nil {
		return "", err
	}
	var accountValue int64
	var count int
	if err = db.QueryRow("SELECT COUNT(*) FROM user_info_tbl WHERE (user_id & 4294967295)=?", int64(owner)).Scan(&count); err != nil || count != 1 {
		return "", errors.New("原目录中的目标用户不唯一")
	}
	if err = db.QueryRow("SELECT account_id FROM user_info_tbl WHERE (user_id & 4294967295)=?", int64(owner)).Scan(&accountValue); err != nil || accountValue == 0 {
		return "", errors.New("原目录中没有有效的目标账号")
	}
	account := fmt.Sprintf("%016x", uint64(accountValue))
	if totals == nil {
		totals = map[int64]int64{}
		for _, file := range r.Files {
			totals[file.EntryID] += file.Size
		}
	}
	titleTotals := map[string]int64{}
	for _, entry := range r.Entries {
		var path string
		var actual, transfer, required, target int64
		if err = db.QueryRow("SELECT path,actual_size,transfer_size,required_size,target_type FROM dir_entry_info_tbl WHERE id=?", entry.ID).Scan(&path, &actual, &transfer, &required, &target); err != nil {
			return "", errors.New("原目录缺少下载条目")
		}
		if !strings.EqualFold(strings.TrimSpace(path), strings.TrimSpace(entry.Path)) || target != 3 || actual != totals[entry.ID] || transfer != actual || required != actual {
			return "", errors.New("主机目录条目与本批备份路径或大小不符，请重新读取目录并下载同一批次")
		}
		titleTotals[entry.TitleID] += actual
	}
	saveKey := "UPPER(TRIM(title_id))"
	names, err := columns(db, "users_savedata_tbl")
	if err != nil {
		return "", err
	}
	for _, name := range names {
		if strings.EqualFold(name, "path_to_title_id") {
			saveKey = `CASE WHEN UPPER(TRIM(path_to_title_id)) GLOB '[A-Z][A-Z][A-Z][A-Z][0-9][0-9][0-9][0-9][0-9]' THEN UPPER(TRIM(path_to_title_id)) ELSE UPPER(TRIM(title_id)) END`
		}
	}
	for title, size := range titleTotals {
		var actual sql.NullInt64
		if err = db.QueryRow("SELECT COUNT(*),MAX(size) FROM users_savedata_tbl WHERE (user_id & 4294967295)=? AND ("+saveKey+")=?", int64(owner), title).Scan(&count, &actual); err != nil || count != 1 || !actual.Valid || actual.Int64 != size {
			return "", errors.New("同一用户和游戏的存档目录不唯一或大小与完整备份不一致，请重新下载该游戏的全部目录")
		}
	}
	if filtered {
		for table, want := range map[string]int{"user_info_tbl": 1, "dir_entry_info_tbl": len(r.Entries), "users_savedata_tbl": len(titleTotals)} {
			if err = db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != want {
				return "", errors.New("传回目录过滤校验失败")
			}
		}
		for _, table := range []string{"app_info_tbl", "app_service_ac_tbl", "app_service_fgc_tbl", "capture_info_tbl"} {
			exists, e := tableExists(db, table)
			if e != nil {
				return "", e
			}
			if exists {
				if e = db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); e != nil || count != 0 {
					return "", errors.New("传回目录辅助数据过滤校验失败")
				}
			}
		}
	}
	return account, nil
}

// This is the same metadata filtering rule as the established desktop return:
// stage a copy, retain the selected user/entries, set the existing account flags,
// and recalculate exact file totals. The original metadata is never rewritten.
func filterMetadata(source, target string, r record, totals map[int64]int64) error {
	if _, err := inspectMetadata(source, r, nil, false); err != nil {
		return err
	}
	raw, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err = writeAtomic(target, raw); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", target)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	names, err := columns(db, "user_info_tbl")
	if err != nil {
		return err
	}
	expected := map[int]string{7: "npenv", 8: "online_user", 9: "target_owner", 10: "target_user_id", 12: "savedata_auto_upload", 13: "savedata_auto_sync"}
	if len(names) != 14 {
		return errors.New("主机用户目录结构不支持安全传回")
	}
	for index, name := range expected {
		if !strings.EqualFold(names[index], name) {
			return errors.New("主机用户目录字段不匹配，已取消传回")
		}
	}
	owner, err := strconv.ParseUint(r.Backup.Owner, 16, 32)
	if err != nil {
		return err
	}
	var actualUser, account int64
	if err = db.QueryRow("SELECT user_id,account_id FROM user_info_tbl WHERE (user_id & 4294967295)=?", int64(owner)).Scan(&actualUser, &account); err != nil {
		return errors.New("原目录缺少目标用户账号")
	}
	saveKey := "UPPER(TRIM(title_id))"
	saveColumns, err := columns(db, "users_savedata_tbl")
	if err != nil {
		return err
	}
	for _, name := range saveColumns {
		if strings.EqualFold(name, "path_to_title_id") {
			saveKey = `CASE WHEN UPPER(TRIM(path_to_title_id)) GLOB '[A-Z][A-Z][A-Z][A-Z][0-9][0-9][0-9][0-9][0-9]' THEN UPPER(TRIM(path_to_title_id)) ELSE UPPER(TRIM(title_id)) END`
		}
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	marks := []string{}
	arguments := []any{}
	titleSet := map[string]bool{}
	titleTotals := map[string]int64{}
	for _, entry := range r.Entries {
		marks = append(marks, "?")
		arguments = append(arguments, entry.ID)
		titleSet[entry.TitleID] = true
		titleTotals[entry.TitleID] += totals[entry.ID]
	}
	if len(marks) == 0 {
		return errors.New("没有要传回的存档目录")
	}
	if _, err = tx.Exec("DELETE FROM dir_entry_info_tbl WHERE id NOT IN ("+strings.Join(marks, ",")+")", arguments...); err != nil {
		return err
	}
	for _, table := range []string{"app_info_tbl", "app_service_ac_tbl", "app_service_fgc_tbl", "capture_info_tbl"} {
		var count int
		if err = tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			if _, err = tx.Exec("DELETE FROM " + table); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec("DELETE FROM user_info_tbl WHERE (user_id & 4294967295)!=?", int64(owner)); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE user_info_tbl SET npenv=?,online_user=?,target_owner=?,target_user_id=?,savedata_auto_upload=?,savedata_auto_sync=? WHERE user_id=?", "np", 1, 1, 0, 1, 1, actualUser); err != nil {
		return err
	}
	titleMarks := []string{}
	saveArgs := []any{int64(owner)}
	for title := range titleSet {
		titleMarks = append(titleMarks, "?")
		saveArgs = append(saveArgs, title)
	}
	if _, err = tx.Exec("DELETE FROM users_savedata_tbl WHERE (user_id & 4294967295)!=? OR ("+saveKey+") NOT IN ("+strings.Join(titleMarks, ",")+")", saveArgs...); err != nil {
		return err
	}
	for title, size := range titleTotals {
		if _, err = tx.Exec("UPDATE users_savedata_tbl SET size=? WHERE (user_id & 4294967295)=? AND ("+saveKey+")=?", size, int64(owner), title); err != nil {
			return err
		}
	}
	for _, entry := range r.Entries {
		size := totals[entry.ID]
		if size < 0 {
			return errors.New("传回文件合计无效")
		}
		result, e := tx.Exec("UPDATE dir_entry_info_tbl SET actual_size=?,transfer_size=?,required_size=? WHERE id=?", size, size, size, entry.ID)
		if e != nil {
			return e
		}
		rows, e := result.RowsAffected()
		if e != nil || rows != 1 {
			return fmt.Errorf("传回目录 %d 不匹配", entry.ID)
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if err = db.Close(); err != nil {
		return err
	}
	_, err = inspectMetadata(target, r, totals, true)
	return err
}
