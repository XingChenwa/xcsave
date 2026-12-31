//go:build !windows && !darwin

package main

func backupVolumeSpace(string) (uint64, uint64) { return 0, 0 }
