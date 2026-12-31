package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"xcsave/modulehub"
	"xcsave/modulehub/wasimodule"
)

// Replace this handler with an existing standard form/editor handler.
// Keep the game parser unchanged when it uses portable Go and /workspace.
func handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path != "/xcsave/form" {
		w.WriteHeader(404)
		fmt.Fprint(w, `{"error":"not found"}`)
		return
	}
	path := filepath.Join(os.Getenv("XCSAVE_MODULE_DATA_DIR"), "example.json")
	values := map[string]any{"note": "Hello from WASI"}
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &values) != nil {
			w.WriteHeader(500)
			fmt.Fprint(w, `{"error":"invalid saved data"}`)
			return
		}
	}
	if r.Method == "POST" {
		var input struct {
			Values map[string]any `json:"values"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"invalid request"}`)
			return
		}
		note, ok := input.Values["note"].(string)
		if !ok || len([]rune(note)) > 120 {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"note must contain at most 120 characters"}`)
			return
		}
		values = map[string]any{"note": note}
		b, _ := json.Marshal(values)
		if err := os.WriteFile(path+".new", b, 0600); err != nil {
			w.WriteHeader(500)
			fmt.Fprint(w, `{"error":"cannot save"}`)
			return
		}
		if err := os.Rename(path+".new", path); err != nil {
			w.WriteHeader(500)
			fmt.Fprint(w, `{"error":"cannot commit"}`)
			return
		}
	}
	json.NewEncoder(w).Encode(modulehub.FormDocument{SchemaVersion: 1, Title: "四端共用模块 / Portable module", Description: "Host: " + os.Getenv("XCSAVE_HOST_OS") + " · " + os.Getenv("XCSAVE_HOST_ARCH") + " · WASI interpreter", Fields: []modulehub.FormField{{ID: "note", Label: "备注 / Note", Type: "text", MaxLength: 120}}, Values: values})
}

func main() {
	if err := wasimodule.Serve(http.HandlerFunc(handler)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
