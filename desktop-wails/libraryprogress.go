package main

import "time"

type LibraryProgress struct {
	Active             bool   `json:"active"`
	Kind               string `json:"kind"`
	Phase              string `json:"phase"`
	PhaseStartedAt     int64  `json:"phaseStartedAt"`
	StartedAt          int64  `json:"startedAt"`
	UpdatedAt          int64  `json:"updatedAt"`
	FilesDone          int    `json:"filesDone"`
	FilesTotal         int    `json:"filesTotal"`
	UploadedBytes      int64  `json:"uploadedBytes"`
	UploadTotalBytes   int64  `json:"uploadTotalBytes"`
	DownloadedBytes    int64  `json:"downloadedBytes"`
	DownloadTotalBytes int64  `json:"downloadTotalBytes"`
}

func (d *Desktop) LibraryProgress() LibraryProgress {
	m := d.ps5transfer
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.libraryProgress
}

func (m *ps5TransferManager) libraryPhase(phase string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.libraryProgress.Active {
		if m.libraryProgress.Phase != phase {
			m.libraryProgress.PhaseStartedAt = time.Now().UnixMilli()
		}
		m.libraryProgress.Phase = phase
		m.libraryProgress.UpdatedAt = time.Now().UnixMilli()
	}
}
func (m *ps5TransferManager) libraryDecryptProgress(p garlicFileJobProgress) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := &m.libraryProgress
	if !s.Active {
		return
	}
	if s.Phase != p.Phase {
		s.PhaseStartedAt = time.Now().UnixMilli()
	}
	s.Phase = p.Phase
	s.FilesDone, s.FilesTotal = p.FilesDone, p.FilesTotal
	s.UploadedBytes, s.UploadTotalBytes = p.UploadedBytes, p.UploadTotalBytes
	s.DownloadedBytes, s.DownloadTotalBytes = p.DownloadedBytes, p.DownloadTotalBytes
	s.UpdatedAt = time.Now().UnixMilli()
}
