package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"xcsave/module-sdk/wasimodule"
)

func handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path != "/xcsave/form" {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	dir := os.Getenv("XCSAVE_MODULE_DATA_DIR")
	if dir == "" {
		http.Error(w, `{"error":"module data directory is not mounted"}`, http.StatusInternalServerError)
		return
	}
	path := filepath.Join(dir, "note.json")
	values := map[string]string{"note": "Hello from WASI"}
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &values) != nil {
			http.Error(w, `{"error":"invalid saved data"}`, http.StatusInternalServerError)
			return
		}
	} else if !os.IsNotExist(err) {
		http.Error(w, `{"error":"cannot read saved data"}`, http.StatusInternalServerError)
		return
	}
	if r.Method == http.MethodPost {
		var input struct {
			Values map[string]string `json:"values"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			http.Error(w, `{"error":"invalid request"}`, http.StatusBadRequest)
			return
		}
		note, ok := input.Values["note"]
		if !ok || len([]rune(note)) > 120 {
			http.Error(w, `{"error":"note must contain at most 120 characters"}`, http.StatusBadRequest)
			return
		}
		values = map[string]string{"note": note}
		data, _ := json.Marshal(values)
		if os.MkdirAll(dir, 0700) != nil || os.WriteFile(path+".new", data, 0600) != nil {
			http.Error(w, `{"error":"cannot save note"}`, http.StatusInternalServerError)
			return
		}
		if os.Rename(path+".new", path) != nil {
			http.Error(w, `{"error":"cannot commit note"}`, http.StatusInternalServerError)
			return
		}
	}
	json.NewEncoder(w).Encode(map[string]any{
		"schemaVersion": 1,
		"title":         "备注 / Note",
		"description":   "WASI stream example; stores demonstration text only.",
		"fields":        []map[string]any{{"id": "note", "label": "备注 / Note", "type": "text", "maxLength": 120}},
		"values":        values,
	})
}

func main() {
	if err := wasimodule.ServeStream(http.HandlerFunc(handler)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
