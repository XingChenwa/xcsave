package main

import (
	"os"
	"testing"
)

func TestAgreementIsAskedOncePerVersion(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	d := &Desktop{}
	if d.AgreementAccepted() {
		t.Fatal("a new profile must be asked")
	}
	if err := d.AcceptAgreement(); err != nil {
		t.Fatal(err)
	}
	if !d.AgreementAccepted() {
		t.Fatal("consent was not remembered")
	}
	// Consent to an earlier text does not cover the current one.
	for _, stale := range []string{`{"version":"2026-01-01","acceptedAt":1}`, `{}`, `not json`} {
		if err := os.WriteFile(agreementPath(), []byte(stale), 0o600); err != nil {
			t.Fatal(err)
		}
		if d.AgreementAccepted() {
			t.Fatalf("accepted %s", stale)
		}
	}
}
