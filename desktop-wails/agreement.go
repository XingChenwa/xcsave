package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// The disclaimer is shown before the workspace opens. Change the version when
// the text changes so existing profiles are asked again.
const agreementVersion = "2026-12-19"

func agreementPath() string { return filepath.Join(accountDataDir(), "agreement.json") }

// AgreementAccepted reports whether this profile accepted the current disclaimer.
func (d *Desktop) AgreementAccepted() bool {
	raw, err := os.ReadFile(agreementPath())
	var saved struct {
		Version string `json:"version"`
	}
	return err == nil && json.Unmarshal(raw, &saved) == nil && saved.Version == agreementVersion
}

// AcceptAgreement records the user's consent in the profile directory.
func (d *Desktop) AcceptAgreement() error {
	if err := os.MkdirAll(accountDataDir(), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]any{"version": agreementVersion, "acceptedAt": time.Now().Unix()})
	if err != nil {
		return err
	}
	return os.WriteFile(agreementPath(), raw, 0o600)
}
