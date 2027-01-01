package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var logDuration = regexp.MustCompile(`(?:elapsed_ms=|duration_ms=)([0-9]+)|([0-9]+) ms`)
var logSensitiveField = regexp.MustCompile(`(?i)(?:worker[ _-]?key|installation[ _-]?id|device[ _-]?code|user[ _-]?code|job[ _-]?token|access[ _-]?token|refresh[ _-]?token|authorization|cookie|set-cookie|password|account[_-]?id)\s*[:=]\s*(?:"[^"]*"|'[^']*'|[^\s,;}]+)`)
var logPrivatePath = regexp.MustCompile(`(?i)(?:^|[\s=:])/(?:users|home|tmp|private|var|volumes|opt|etc|mnt|media)/\S+`)

func completeLogMetadata(e *ClientLogEntry) {
	if e.Provider == "" {
		if strings.Contains(e.Message, "SaveNexus(CN)") {
			e.Provider = "moon"
		} else if strings.Contains(e.Message, "GarlicSaves") {
			e.Provider = "garlic"
		}
	}
	if matches := logHTTPStatus.FindStringSubmatch(e.Detail); len(matches) > 1 {
		n, _ := strconv.Atoi(matches[1])
		e.HTTPStatus = &n
	}
	if matches := logDuration.FindStringSubmatch(e.Detail); len(matches) > 1 {
		value := matches[1]
		if value == "" {
			value = matches[2]
		}
		n, _ := strconv.ParseInt(value, 10, 64)
		e.DurationMs = &n
	}
	action := e.Message
	if parts := strings.Split(action, " · "); len(parts) > 1 {
		if strings.HasPrefix(parts[0], "SaveNexus(CN)") || strings.HasPrefix(parts[0], "GarlicSaves") {
			action = parts[len(parts)-1]
		} else {
			action = parts[0]
		}
	}
	var slug strings.Builder
	separator := false
	for _, r := range strings.ToLower(action) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if separator && slug.Len() > 0 {
				slug.WriteByte('.')
			}
			slug.WriteRune(r)
			separator = false
		} else {
			separator = true
		}
	}
	if slug.Len() == 0 {
		slug.WriteString(e.Level)
	}
	e.Event = e.Source + "." + slug.String()
}

func (c *garlicClient) logJobState(job SaveServiceJob, elapsed int64) {
	provider := "GarlicSaves"
	if c.moonEnabled.Load() {
		provider = "SaveNexus(CN)"
	}
	state := "unknown"
	switch job.Status {
	case "queued", "pending", "running", "processing", "done", "failed", "error", "cancelled":
		state = job.Status
	}
	pos, total := "unknown", "unknown"
	if job.QueuePosition != nil {
		pos = fmt.Sprint(*job.QueuePosition)
	}
	if job.QueueTotal != nil {
		total = fmt.Sprint(*job.QueueTotal)
	}
	digest := sha256.Sum256([]byte(job.ID))
	level := "info"
	if state == "failed" || state == "error" {
		level = "error"
	}
	detail := fmt.Sprintf("job_trace=%x state=%s queue_position=%s queue_total=%s elapsed_ms=%d", digest[:4], state, pos, total, elapsed)
	if job.Error != "" {
		safeError := job.Error
		if job.ID != "" {
			safeError = strings.ReplaceAll(safeError, job.ID, "[job]")
		}
		detail += " · " + logDetail(errors.New(safeError))
	}
	c.logs.add(level, "service", provider+" · job.state", detail)
}

func cloneDiagnosticEntries(entries []ClientLogEntry) []ClientLogEntry {
	rows := append([]ClientLogEntry{}, entries...)
	for i, row := range rows {
		if row.DurationMs != nil {
			v := *row.DurationMs
			rows[i].DurationMs = &v
		}
		if row.HTTPStatus != nil {
			v := *row.HTTPStatus
			rows[i].HTTPStatus = &v
		}
	}
	return rows
}
