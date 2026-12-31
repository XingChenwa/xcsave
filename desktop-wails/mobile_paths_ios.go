package main

import (
	"encoding/json"
	"github.com/wailsapp/wails/v3/pkg/application"
	"net/url"
)

func mobileStoragePath() string                        { return application.IOS.StoragePath() }
func mobileSecureSet(key, value string) error          { return application.IOS.SecureSet(key, value) }
func mobileSecureGet(key string) (string, bool, error) { return application.IOS.SecureGet(key) }

func mobileShareFile(path string) error {
	payload, err := json.Marshal(map[string]string{"url": (&url.URL{Scheme: "file", Path: path}).String()})
	if err != nil {
		return err
	}
	application.IOS.Share(string(payload))
	return nil
}
