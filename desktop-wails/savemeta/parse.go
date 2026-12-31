package savemeta

import (
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

type User struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SaveCount int    `json:"saveCount"`
}

type SaveEntry struct {
	ID        int64  `json:"id"`
	Path      string `json:"path"`
	TitleID   string `json:"titleId"`
	TitleName string `json:"titleName,omitempty"`
	Owner     string `json:"owner"`
	Size      int64  `json:"size"`
}

type Manifest struct {
	Users      []User      `json:"users"`
	Saves      []SaveEntry `json:"saves"`
	OtherSaves []SaveEntry `json:"otherSaves,omitempty"`
}

var titleIDPattern = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}$`)

// Load reads the PS5 metadata.db written by the data-channel catalogue
// request. When titleIDs is empty, every valid game save is returned in Saves
// (game-agnostic Raw catalogue); otherwise only entries matching titleIDs are
// returned as saves and the rest are placed in OtherSaves.
func Load(path string, titleIDs []string) (Manifest, error) {
	if strings.TrimSpace(path) == "" {
		return Manifest{}, fmt.Errorf("metadata path is required")
	}
	titles := make(map[string]struct{}, len(titleIDs))
	for _, title := range titleIDs {
		title = strings.ToUpper(strings.TrimSpace(title))
		if title != "" {
			titles[title] = struct{}{}
		}
	}
	allTitles := len(titles) == 0
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return Manifest{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		return Manifest{}, fmt.Errorf("打开 PS5 存档目录：%w", err)
	}

	users := map[string]*User{}
	userRows, err := db.Query("SELECT user_id,user_name,login_id,online_id FROM user_info_tbl")
	if err != nil {
		return Manifest{}, fmt.Errorf("读取 PS5 用户列表：%w", err)
	}
	for userRows.Next() {
		var rawID int64
		var userName, loginID, onlineID sql.NullString
		if err := userRows.Scan(&rawID, &userName, &loginID, &onlineID); err != nil {
			userRows.Close()
			return Manifest{}, fmt.Errorf("读取 PS5 用户列表：%w", err)
		}
		id := formatUserID(rawID)
		users[id] = &User{ID: id, Name: firstNonEmpty("PS5 用户", userName.String, onlineID.String, loginID.String)}
	}
	if err := userRows.Err(); err != nil {
		userRows.Close()
		return Manifest{}, fmt.Errorf("读取 PS5 用户列表：%w", err)
	}
	userRows.Close()

	gameNames := map[string]string{}
	if nameRows, err := db.Query("SELECT user_id,title_id,title_name FROM users_savedata_tbl"); err == nil {
		for nameRows.Next() {
			var rawID int64
			var titleID, titleName sql.NullString
			if err := nameRows.Scan(&rawID, &titleID, &titleName); err != nil {
				break
			}
			name := cleanTitleName(titleName.String)
			if name != "" && titleID.Valid {
				gameNames[formatUserID(rawID)+":"+strings.ToUpper(titleID.String)] = name
			}
		}
		nameRows.Close()
	}

	saves := make([]SaveEntry, 0)
	otherSaves := make([]SaveEntry, 0)
	entryRows, err := db.Query("SELECT id,path,actual_size,target_type FROM dir_entry_info_tbl ORDER BY id")
	if err != nil {
		return Manifest{}, fmt.Errorf("读取 PS5 存档目录：%w", err)
	}
	for entryRows.Next() {
		var id, actualSize, targetType int64
		var path string
		if err := entryRows.Scan(&id, &path, &actualSize, &targetType); err != nil {
			entryRows.Close()
			return Manifest{}, fmt.Errorf("读取 PS5 存档目录：%w", err)
		}
		parts := pathParts(path)
		if targetType != 3 || len(parts) < 5 {
			continue
		}
		titleID := strings.ToUpper(parts[len(parts)-1])
		owner := strings.ToLower(parts[2])
		entry := SaveEntry{
			ID:        id,
			Path:      path,
			TitleID:   titleID,
			TitleName: gameNames[owner+":"+titleID],
			Owner:     owner,
			Size:      actualSize,
		}
		if !titleIDPattern.MatchString(titleID) {
			continue
		}
		if !allTitles {
			if _, ok := titles[titleID]; !ok {
				otherSaves = append(otherSaves, entry)
				continue
			}
		}
		saves = append(saves, entry)
		if user, ok := users[owner]; ok {
			user.SaveCount++
		} else {
			users[owner] = &User{ID: owner, Name: owner, SaveCount: 1}
		}
	}
	if err := entryRows.Err(); err != nil {
		entryRows.Close()
		return Manifest{}, fmt.Errorf("读取 PS5 存档目录：%w", err)
	}
	entryRows.Close()

	list := make([]User, 0, len(users))
	for _, user := range users {
		list = append(list, *user)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return Manifest{Users: list, Saves: saves, OtherSaves: otherSaves}, nil
}

func formatUserID(id int64) string {
	value := strconv.FormatInt(id, 16)
	for len(value) < 8 {
		value = "0" + value
	}
	if id < 0 {
		// Dart's toRadixString keeps the sign; the negative-user rewrite path is
		// an upload concern, so preserve the visible identity instead of masking.
		value = strconv.FormatInt(id, 16)
	}
	return strings.ToLower(value)
}

func firstNonEmpty(fallback string, values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return fallback
}

func cleanTitleName(value string) string {
	var builder strings.Builder
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			continue
		}
		builder.WriteRune(r)
	}
	name := strings.TrimSpace(builder.String())
	if len(name) > 160 {
		return ""
	}
	return name
}

func pathParts(path string) []string {
	raw := strings.Split(path, "/")
	parts := raw[:0]
	for _, part := range raw {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}
