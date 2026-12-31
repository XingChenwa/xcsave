package main

import (
	"sync"
	"time"
)

type VodkaOperationProgress struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	Message   string `json:"message"`
	Step      int    `json:"step"`
	Steps     int    `json:"steps"`
	StartedAt int64  `json:"startedAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

type vodkaProgressState struct {
	mu    sync.Mutex
	value VodkaOperationProgress
}

type vodkaProgressHandle struct {
	state     *vodkaProgressState
	id        string
	cancelled bool
}

// This lock is deliberately separate from pcManager.Mutex. Progress queries
// must keep answering while a native operation or the filesystem VM is busy.
func (d *Desktop) VodkaOperationProgress() VodkaOperationProgress {
	d.pc.progress.mu.Lock()
	defer d.pc.progress.mu.Unlock()
	return d.pc.progress.value
}

func (d *Desktop) vodkaProgress(kind string, steps int, message string) *vodkaProgressHandle {
	s := &d.pc.progress
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	s.value = VodkaOperationProgress{ID: pcID(), Kind: kind, Status: "busy", Message: message, Step: 1, Steps: steps, StartedAt: now, UpdatedAt: now}
	return &vodkaProgressHandle{state: s, id: s.value.ID}
}

func (p *vodkaProgressHandle) stage(step int, message string) {
	if p == nil {
		return
	}
	p.state.mu.Lock()
	defer p.state.mu.Unlock()
	s := &p.state.value
	if s.ID != p.id || s.Status != "busy" {
		return
	}
	s.Step = max(s.Step, min(step, s.Steps))
	s.Message = message
	s.UpdatedAt = time.Now().UnixMilli()
}

func (p *vodkaProgressHandle) cancel() {
	if p != nil {
		p.cancelled = true
	}
}

func (p *vodkaProgressHandle) finish(err *error) {
	if p == nil {
		return
	}
	p.state.mu.Lock()
	defer p.state.mu.Unlock()
	s := &p.state.value
	if s.ID != p.id {
		return
	}
	s.UpdatedAt = time.Now().UnixMilli()
	switch {
	case err != nil && *err != nil:
		s.Status = "error"
		s.Message = "操作未完成"
	case p.cancelled:
		s.Status = "cancel"
		s.Message = "已取消"
	default:
		s.Status = "done"
		s.Step = s.Steps
		s.Message = "已完成"
	}
}
