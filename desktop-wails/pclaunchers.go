package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// PC save launchers supported by the desktop client. The first four store
// Xbox XGameSave containers under <data>/7952987A/saves, which the bundled
// runtime already reads and writes. CNF Launcher uses the same ASAV/header
// blobs in its GameSave layout and is adapted by pcsave_cnf.go.
const (
	pcLauncherVodka    = "vodka"
	pcLauncherTequila  = "tequila"
	pcLauncherLarpCity = "larpcity"
	pcLauncherDarner   = "darner"
	pcLauncherCNF      = "cnf"
)

type pcLauncherDef struct {
	ID     string
	Name   string
	Detail string
	Format string // xgamesave or cnf
}

var pcLauncherDefs = []pcLauncherDef{
	{ID: pcLauncherVodka, Name: "VODKA / Vodka Continued", Detail: "共用存档目录", Format: "xgamesave"},
	{ID: pcLauncherTequila, Name: "Tequila", Detail: "Tequila 启动器", Format: "xgamesave"},
	{ID: pcLauncherLarpCity, Name: "LarpCity", Detail: "LarpCity 启动器", Format: "xgamesave"},
	{ID: pcLauncherDarner, Name: "Darner", Detail: "Darner 启动器", Format: "xgamesave"},
	{ID: pcLauncherCNF, Name: "CNF Launcher", Detail: "CNF 中文启动器", Format: "cnf"},
}

type PCSaveLauncherInfo struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Detail        string `json:"detail"`
	Detected      bool   `json:"detected"`
	Folder        string `json:"folder"`
	DefaultFolder string `json:"defaultFolder"`
	AutoDetected  bool   `json:"autoDetected"`
	Slots         int    `json:"slots"`
	Running       bool   `json:"running"`
	Writable      bool   `json:"writable"`
	WriteReason   string `json:"writeReason,omitempty"`
	Format        string `json:"format"`
	Selected      bool   `json:"selected"`
}

type PCSaveLaunchersState struct {
	Launchers []PCSaveLauncherInfo `json:"launchers"`
	Selected  string               `json:"selected"`
	Warnings  []string             `json:"warnings"`
}

type pcLaunchersConfig struct {
	Selected string            `json:"selected,omitempty"`
	Folders  map[string]string `json:"folders,omitempty"`
}

func pcLauncherByID(id string) (pcLauncherDef, bool) {
	for _, def := range pcLauncherDefs {
		if def.ID == id {
			return def, true
		}
	}
	return pcLauncherDef{}, false
}

func pcLauncherName(id string) string {
	if def, ok := pcLauncherByID(id); ok {
		return def.Name
	}
	return "启动器"
}

func pcLauncherBackupLabel(id string) string {
	switch id {
	case pcLauncherTequila:
		return "Tequila"
	case pcLauncherLarpCity:
		return "LarpCity"
	case pcLauncherDarner:
		return "Darner"
	case pcLauncherCNF:
		return "CNF"
	default:
		return "VODKA"
	}
}

func pcLaunchersConfigPath() string {
	return filepath.Join(accountDataDir(), "pc", "launchers.json")
}

func pcLaunchersLoad() pcLaunchersConfig {
	var cfg pcLaunchersConfig
	if raw, err := os.ReadFile(pcLaunchersConfigPath()); err == nil {
		_ = json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}), &cfg)
	}
	if cfg.Folders == nil {
		cfg.Folders = map[string]string{}
	}
	if _, ok := pcLauncherByID(cfg.Selected); !ok {
		cfg.Selected = pcLauncherVodka
	}
	// Migrate the single-launcher VODKA selection written by older clients.
	if cfg.Folders[pcLauncherVodka] == "" {
		if legacy := vodkaSelected(); legacy != "" {
			cfg.Folders[pcLauncherVodka] = legacy
		}
	}
	return cfg
}

func pcLaunchersSave(cfg pcLaunchersConfig) error {
	if cfg.Folders == nil {
		cfg.Folders = map[string]string{}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(pcLaunchersConfigPath()), 0700); err != nil {
		return err
	}
	return os.WriteFile(pcLaunchersConfigPath(), raw, 0600)
}

func pcLauncherSetFolder(cfg *pcLaunchersConfig, id, folder string) {
	if cfg.Folders == nil {
		cfg.Folders = map[string]string{}
	}
	cfg.Folders[id] = folder
	cfg.Selected = id
}

func pcSelectedLauncher(cfg pcLaunchersConfig) string {
	if _, ok := pcLauncherByID(cfg.Selected); ok {
		return cfg.Selected
	}
	return pcLauncherVodka
}

func pcValidateLauncherFolder(id, path string) (string, error) {
	def, ok := pcLauncherByID(id)
	if !ok {
		return "", errors.New("不支持的启动器")
	}
	path = strings.Trim(strings.TrimSpace(path), `"`)
	if def.Format == "cnf" {
		root, err := cnfFolderRoot(path)
		if err == nil {
			return root, nil
		}
		if _, xerr := vodkaFolder(path); xerr == nil {
			return "", errors.New("这是 XGameSave 启动器的 data 目录，请选择 CNF 启动器含 GameSave 的目录")
		}
		return "", err
	}
	if root, err := vodkaFolder(path); err == nil {
		return root, nil
	}
	if _, cerr := cnfFolderRoot(path); cerr == nil {
		return "", errors.New("这是 CNF 启动器的目录，请选择 CNF Launcher 或 XGameSave 启动器的 data 目录")
	}
	return "", errors.New("所选目录不含 7952987A/saves；请先在启动器中保存一次，或选择 data 存档目录")
}

// pcsaveFolder normalizes an already supported save folder to its canonical
// root and format. It accepts both XGameSave data trees and CNF GameSave roots.
func pcsaveFolder(path string) (root, kind string, err error) {
	if canonical, e := vodkaFolder(path); e == nil {
		return canonical, "xgamesave", nil
	}
	if canonical, e := cnfFolderRoot(path); e == nil {
		return canonical, "cnf", nil
	}
	return "", "", errors.New("所选目录不是受支持的启动器存档目录：需要包含 7952987A/saves 或 CNF 启动器的 GameSave")
}

func pcFoldersEqual(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca, errA := filepath.Abs(a)
	cb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(ca); err == nil {
		ca = resolved
	}
	if resolved, err := filepath.EvalSymlinks(cb); err == nil {
		cb = resolved
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(ca), filepath.Clean(cb))
	}
	return filepath.Clean(ca) == filepath.Clean(cb)
}

// pcLauncherCandidates returns only likely locations for a launcher. It never
// scans fixed drives; LOCALAPPDATA is inspected one or two levels deep for
// LarpCity builds because their bundled launchers keep data next to larp.exe.
func pcLauncherCandidates(id string) []string {
	var found []string
	add := func(path string) {
		path = strings.Trim(strings.TrimSpace(path), `"`)
		if path != "" {
			found = append(found, filepath.Clean(path))
		}
	}
	roaming, local := os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")
	readConfig := func(base string) (dataDir, gameDir string) {
		var cfg struct {
			Paths struct {
				DataDir string `json:"dataDir"`
				GameDir string `json:"gameDir"`
			} `json:"paths"`
		}
		raw, err := os.ReadFile(filepath.Join(base, "launcher-config.json"))
		if err != nil || json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}), &cfg) != nil {
			return "", ""
		}
		return cfg.Paths.DataDir, cfg.Paths.GameDir
	}
	switch id {
	case pcLauncherVodka:
		found = append(found, vodkaCandidates()...)
		if local != "" {
			add(filepath.Join(local, "VodkaContinued", "Native", "data"))
			add(filepath.Join(local, "VodkaContinued", "data"))
			add(filepath.Join(local, "Vodka", "data"))
		}
	case pcLauncherTequila:
		add(os.Getenv("LARP_DATA_DIR"))
		if game := os.Getenv("LARP_GAME_DIR"); game != "" {
			add(filepath.Join(game, "data"))
		}
		if roaming != "" {
			base := filepath.Join(roaming, "app.tequila.launcher")
			add(filepath.Join(base, "data"))
			dataDir, gameDir := readConfig(base)
			add(dataDir)
			if gameDir != "" {
				add(filepath.Join(gameDir, "data"))
			}
		}
		if local != "" {
			add(filepath.Join(local, "Tequila", "data"))
		}
		if runtime.GOOS == "windows" {
			add(`F:\UserData\tequila-launcher\data`)
		}
	case pcLauncherLarpCity:
		add(os.Getenv("LARP_DATA_DIR"))
		add(os.Getenv("LARP_LINUX_DATA"))
		if local != "" {
			add(filepath.Join(local, "larp", "data"))
			add(filepath.Join(local, "LarpCity", "data"))
			entries, err := os.ReadDir(local)
			if err == nil {
				if len(entries) > 200 {
					entries = entries[:200]
				}
				for _, entry := range entries {
					if !entry.IsDir() {
						continue
					}
					name := strings.ToLower(entry.Name())
					if !strings.Contains(name, "larp") && !strings.Contains(name, "americas") && !strings.Contains(name, "gta") {
						continue
					}
					dir := filepath.Join(local, entry.Name())
					add(filepath.Join(dir, "data"))
					sub, err := os.ReadDir(dir)
					if err != nil {
						continue
					}
					for _, child := range sub {
						if child.IsDir() {
							add(filepath.Join(dir, child.Name(), "data"))
						}
					}
				}
			}
		}
		if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
			add(filepath.Join(xdg, "larp", "data"))
		}
	case pcLauncherDarner:
		add(os.Getenv("DARNER_DATA_DIR"))
		if home := os.Getenv("DARNER_HOME"); home != "" {
			add(filepath.Join(home, "data"))
		}
		if local != "" {
			add(filepath.Join(local, "darner", "data"))
		}
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			add(filepath.Join(xdg, "darner", "data"))
		}
	case pcLauncherCNF:
		if local != "" {
			add(filepath.Join(local, "cnf"))
			add(filepath.Join(local, "CNF"))
		}
		if roaming != "" {
			add(filepath.Join(roaming, "cnf"))
		}
	}
	// Deduplicate while preserving priority.
	seen := map[string]bool{}
	out := make([]string, 0, len(found))
	for _, path := range found {
		key := strings.ToLower(filepath.Clean(path))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, path)
	}
	return out
}

func pcResolveLauncherFolder(id, saved string) (folder string, auto bool) {
	if saved != "" {
		if canonical, err := pcValidateLauncherFolder(id, saved); err == nil {
			return canonical, false
		}
	}
	for _, candidate := range pcLauncherCandidates(id) {
		if canonical, err := pcValidateLauncherFolder(id, candidate); err == nil {
			return canonical, true
		}
	}
	return "", false
}

func pcLauncherDefaultFolder(id string) string {
	for _, candidate := range pcLauncherCandidates(id) {
		if canonical, err := pcValidateLauncherFolder(id, candidate); err == nil {
			return canonical
		}
	}
	return ""
}

func pcLauncherRunning() (running string, supported bool, err error) {
	switch runtime.GOOS {
	case "windows":
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "tasklist", "/FO", "CSV", "/NH")
		cmd.SysProcAttr = externalModuleSysProcAttr()
		out, e := cmd.Output()
		if e != nil {
			return "", true, errors.New("无法确认启动器与游戏已关闭，本次不会写入存档")
		}
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, `"`) {
				continue
			}
			end := strings.Index(line[1:], `"`)
			if end < 0 {
				continue
			}
			name := line[1 : end+1]
			if pcIsGameProcess(name) {
				return name, true, nil
			}
		}
		return "", true, nil
	case "linux":
		entries, e := os.ReadDir("/proc")
		if e != nil {
			return "", true, errors.New("无法确认启动器与游戏已关闭，本次不会写入存档")
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			raw, e := os.ReadFile(filepath.Join("/proc", entry.Name(), "comm"))
			if e != nil {
				continue
			}
			name := strings.TrimSpace(string(raw))
			if pcIsGameProcess(name) {
				return name, true, nil
			}
		}
		return "", true, nil
	default:
		return "", false, nil
	}
}

func pcIsGameProcess(name string) bool {
	name = strings.ToLower(strings.Trim(strings.TrimSpace(name), `"`))
	name = strings.TrimSuffix(name, ".exe")
	if name == "" {
		return false
	}
	if name == "larp" || name == "cnf" || name == "cnf-zh" || name == "larpcity" {
		return true
	}
	for _, part := range []string{"vodka", "tequila", "darner", "larpcity", "cnf-launcher", "cnf-launcher-zh", "cnf-zh", "larp-"} {
		if strings.Contains(name, part) {
			return true
		}
	}
	return strings.HasPrefix(name, "cnf")
}

// pcsaveGameClosed verifies no known launcher/game process is running. Writes
// and sync are refused whenever the check cannot be completed or the host does
// not support direct write-back.
func pcsaveGameClosed(launcherID string) error {
	running, supported, err := pcLauncherRunning()
	if err != nil {
		return err
	}
	if !supported {
		return errors.New("本设备可编辑副本并另存 ASAV；直接写回启动器存档仅支持 Windows 和 Linux")
	}
	if running != "" {
		return fmt.Errorf("请先关闭正在运行的启动器或游戏（%s），再写入或同步存档", running)
	}
	return nil
}

func pcLauncherWriteState(running string, supported bool, err error) (isRunning bool, writable bool, reason string) {
	isRunning = running != "" || (err != nil && supported)
	if err != nil {
		return isRunning, false, err.Error()
	}
	if !supported {
		return false, false, "本设备可编辑副本并另存 ASAV；直接写回仅支持 Windows 和 Linux"
	}
	if running != "" {
		return true, false, fmt.Sprintf("请先关闭正在运行的启动器或游戏（%s）", running)
	}
	return false, true, ""
}

func pcCountStorySlots(id, folder string) int {
	if folder == "" {
		return 0
	}
	if id == pcLauncherCNF {
		return cnfCount(folder)
	}
	saves := filepath.Join(folder, pcXGameTitle, "saves")
	providers, err := os.ReadDir(saves)
	if err != nil {
		return 0
	}
	count := 0
	for _, provider := range providers {
		if !provider.IsDir() {
			continue
		}
		configs, err := os.ReadDir(filepath.Join(saves, provider.Name()))
		if err != nil {
			continue
		}
		for _, config := range configs {
			if !config.IsDir() {
				continue
			}
			containers, err := os.ReadDir(filepath.Join(saves, provider.Name(), config.Name()))
			if err != nil {
				continue
			}
			for _, container := range containers {
				if !container.IsDir() {
					continue
				}
				slot, _, ok := strings.Cut(container.Name(), "~")
				if ok && pcStorySlotPattern.MatchString(slot) {
					count++
				}
			}
		}
	}
	return count
}

func pcLaunchersStateLocked() PCSaveLaunchersState {
	cfg := pcLaunchersLoad()
	state := PCSaveLaunchersState{Launchers: make([]PCSaveLauncherInfo, 0, len(pcLauncherDefs)), Selected: pcSelectedLauncher(cfg), Warnings: []string{}}
	running, supported, runErr := pcLauncherRunning()
	isRunning, writable, reason := pcLauncherWriteState(running, supported, runErr)
	for _, def := range pcLauncherDefs {
		folder, auto := pcResolveLauncherFolder(def.ID, cfg.Folders[def.ID])
		slots := 0
		if folder != "" {
			slots = pcCountStorySlots(def.ID, folder)
		}
		state.Launchers = append(state.Launchers, PCSaveLauncherInfo{
			ID: def.ID, Name: def.Name, Detail: def.Detail, Format: def.Format,
			Detected: folder != "", Folder: folder, DefaultFolder: pcLauncherDefaultFolder(def.ID),
			AutoDetected: auto, Slots: slots, Running: isRunning, Writable: writable,
			WriteReason: reason, Selected: def.ID == state.Selected,
		})
	}
	return state
}

func (d *Desktop) PCSaveLaunchers() (PCSaveLaunchersState, error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	return pcLaunchersStateLocked(), nil
}

func (d *Desktop) SelectPCSaveLauncher(id string) (PCSaveLaunchersState, error) {
	if _, ok := pcLauncherByID(id); !ok {
		return PCSaveLaunchersState{}, errors.New("不支持的启动器")
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	cfg := pcLaunchersLoad()
	cfg.Selected = id
	if err := pcLaunchersSave(cfg); err != nil {
		return PCSaveLaunchersState{}, err
	}
	return pcLaunchersStateLocked(), nil
}

func (d *Desktop) SelectPCSaveLauncherFolder(id, path string) (PCSaveLaunchersState, error) {
	def, ok := pcLauncherByID(id)
	if !ok {
		return PCSaveLaunchersState{}, errors.New("不支持的启动器")
	}
	if strings.TrimSpace(path) == "" {
		title := fmt.Sprintf("选择 %s 的 data 存档目录", def.Name)
		if def.Format == "cnf" {
			title = "选择 CNF 启动器的数据目录（含 GameSave）"
		}
		chosen, err := pcChoose(title)
		if err != nil {
			return PCSaveLaunchersState{}, err
		}
		if chosen == "" {
			d.pc.Lock()
			defer d.pc.Unlock()
			return pcLaunchersStateLocked(), nil
		}
		path = chosen
	}
	folder, err := pcValidateLauncherFolder(id, path)
	if err != nil {
		return PCSaveLaunchersState{}, err
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	cfg := pcLaunchersLoad()
	pcLauncherSetFolder(&cfg, id, folder)
	if err := pcLaunchersSave(cfg); err != nil {
		return PCSaveLaunchersState{}, err
	}
	if id == pcLauncherVodka {
		// Keep the legacy file usable for older builds that still read it.
		if raw, e := json.Marshal(map[string]string{"folder": folder}); e == nil {
			_ = os.MkdirAll(filepath.Dir(vodkaConfigPath()), 0700)
			_ = os.WriteFile(vodkaConfigPath(), raw, 0600)
		}
	}
	return pcLaunchersStateLocked(), nil
}

func pcLauncherForFolder(folder string) string {
	if folder == "" {
		return pcLauncherVodka
	}
	if root, err := cnfFolderRoot(folder); err == nil && pcFoldersEqual(root, folder) {
		return pcLauncherCNF
	}
	cfg := pcLaunchersLoad()
	for _, def := range pcLauncherDefs {
		if pcFoldersEqual(cfg.Folders[def.ID], folder) {
			return def.ID
		}
	}
	lower := strings.ToLower(filepath.Clean(folder))
	switch {
	case strings.Contains(lower, "app.tequila"):
		return pcLauncherTequila
	case strings.Contains(lower, "darner"):
		return pcLauncherDarner
	case strings.Contains(lower, "larpcity"):
		return pcLauncherLarpCity
	case strings.Contains(lower, "vodkacontinued") || strings.Contains(lower, "app.skuza.vodka") || strings.Contains(lower, "vodka"):
		return pcLauncherVodka
	case strings.Contains(lower, "larp"):
		return pcLauncherLarpCity
	}
	return pcSelectedLauncher(cfg)
}

func pcOriginLauncher(origin VodkaOrigin) string {
	if _, ok := pcLauncherByID(origin.Launcher); ok {
		return origin.Launcher
	}
	return pcLauncherForFolder(origin.Folder)
}
