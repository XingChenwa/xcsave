package main

import (
	"encoding/json"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func mobileStoragePath() string                        { return application.Android.StoragePath() }
func mobileSecureSet(key, value string) error          { return application.Android.SecureSet(key, value) }
func mobileSecureGet(key string) (string, bool, error) { return application.Android.SecureGet(key) }

func mobileShareFile(path string) error {
	payload, err := json.Marshal(map[string]string{"file": path})
	if err != nil {
		return err
	}
	application.Android.Share(string(payload))
	return nil
}
