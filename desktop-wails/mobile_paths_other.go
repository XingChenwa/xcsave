//go:build !android && !ios

package main

import "fmt"

func mobileStoragePath() string    { return "" }
func mobileShareFile(string) error { return fmt.Errorf("系统分享仅用于手机版") }
