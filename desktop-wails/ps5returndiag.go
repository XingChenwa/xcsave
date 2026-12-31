package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// These are the only fields allowed in support reports. Never serialize the
// download record or service error: both can contain identities and paths.
type returnDiagnostic struct {
	ID             string `json:"id"`
	Time           string `json:"time"`
	Version        string `json:"version"`
	Build          string `json:"build"`
	Stage          string `json:"stage"`
	Reason         string `json:"reason"`
	Scope          string `json:"scope,omitempty"`
	Title          string `json:"titleId,omitempty"`
	Rows           int    `json:"rows"`
	Expected       int64  `json:"recordBytes"`
	Actual         int64  `json:"catalogBytes"`
	Transfer       int64  `json:"transferBytes,omitempty"`
	Required       int64  `json:"requiredBytes,omitempty"`
	Files          int    `json:"files,omitempty"`
	TitleImages    int    `json:"titleImages,omitempty"`
	ImageBytes     int64  `json:"imageBytes,omitempty"`
	SelectedImages int    `json:"selectedImages,omitempty"`
	SelectedBytes  int64  `json:"selectedBytes,omitempty"`
	IDRows         *int   `json:"appIdRows,omitempty"`
	DirectoryRows  *int   `json:"directoryIdRows,omitempty"`
}
type catalogProblem struct {
	error
	detail returnDiagnostic
}

var diagnosticTitle = regexp.MustCompile("^[A-Z]{4}[0-9]{5}$")

// Count only the affected game. These totals distinguish catalog sizes
// that include sidecar files from an accidentally compared single slot.
func (d *returnDiagnostic) countImages(r ps5DownloadRecord) {
	entries := map[int64]bool{}
	for _, entry := range r.Entries {
		if strings.EqualFold(strings.TrimSpace(entry.TitleID), d.Title) {
			entries[entry.ID] = true
		}
	}
	for _, f := range r.Files {
		if !entries[f.EntryID] || !f.Image {
			continue
		}
		d.TitleImages++
		d.ImageBytes += f.Size
		if r.editableImage(f) {
			d.SelectedImages++
			d.SelectedBytes += f.Size
		}
	}
}

func (m *ps5TransferManager) recordReturnFailure(stage string, err error) error {
	var issue *catalogProblem
	detail := returnDiagnostic{Reason: "backup_check", Rows: -1, Expected: -1, Actual: -1}
	if errors.As(err, &issue) {
		detail = issue.detail
	}
	if !diagnosticTitle.MatchString(detail.Title) {
		detail.Title = ""
	}
	switch detail.Scope {
	case decryptAll, decryptGame, decryptSlot:
	default:
		detail.Scope = ""
	}
	detail.Stage = stage
	detail.Time = time.Now().UTC().Format(time.RFC3339)
	detail.ID = rand.Text()[:10]
	detail.Version, detail.Build = betaVersion, betaBuild
	raw, marshalErr := json.Marshal(detail)
	if marshalErr != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnDiagnosticID, m.returnDiagnosticText = detail.ID, string(raw)
	m.logs.add("error", "return", "传回检查失败 · "+detail.ID, string(raw))
	return fmt.Errorf("%w（诊断编号 %s）", err, detail.ID)
}

func (d *Desktop) PS5ReturnDiagnostic(id string) (string, error) {
	m := d.ps5transfer
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" || m.returnDiagnosticID != id {
		return "", errors.New("本次诊断已过期，请重新检查")
	}
	return m.returnDiagnosticText, nil
}
