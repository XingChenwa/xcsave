package main

import "strings"

type ClientLogFilter struct {
	Category string `json:"category"`
	Provider string `json:"provider"`
	Source   string `json:"source"`
	Level    string `json:"level"`
	Query    string `json:"query"`
}

func filterDiagnosticLogs(entries []ClientLogEntry, filter ClientLogFilter) []ClientLogEntry {
	rows := make([]ClientLogEntry, 0, len(entries))
	terms := strings.Fields(strings.ToLower(filter.Query))
	for _, entry := range entries {
		if filter.Category != "" && entry.Category != filter.Category || filter.Provider != "" && entry.Provider != filter.Provider || filter.Source != "" && entry.Source != filter.Source || filter.Level != "" && entry.Level != filter.Level {
			continue
		}
		haystack := strings.ToLower(entry.Time + " " + entry.Message + " " + entry.Detail + " " + entry.Version + " " + entry.Build + " " + entry.Source + " " + entry.Category + " " + entry.Provider)
		matched := true
		for _, term := range terms {
			if !strings.Contains(haystack, term) {
				matched = false
				break
			}
		}
		if matched {
			rows = append(rows, entry)
		}
	}
	return rows
}
func (d *Desktop) ExportFilteredClientLogs(filter ClientLogFilter) (bool, error) {
	return d.exportDiagnosticLogs(filter)
}
