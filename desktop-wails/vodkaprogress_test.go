package main

import (
	"errors"
	"testing"
	"time"
)

func TestVodkaProgressReadableDuringLockedOperation(t *testing.T) {
	d := &Desktop{}
	d.pc.Lock()
	p := d.vodkaProgress("import", 5, "reading")
	p.stage(3, "converting")
	read := make(chan VodkaOperationProgress, 1)
	go func() { read <- d.VodkaOperationProgress() }()
	select {
	case status := <-read:
		if status.ID == "" || status.Kind != "import" || status.Status != "busy" || status.Step != 3 || status.Steps != 5 || status.Message != "converting" {
			t.Fatal(status)
		}
	case <-time.After(time.Second):
		d.pc.Unlock()
		t.Fatal("progress query blocked on operation mutex")
	}
	d.pc.Unlock()
	err := errors.New("test failure")
	p.finish(&err)
	if status := d.VodkaOperationProgress(); status.Status != "error" || status.Step != 3 {
		t.Fatal("failed operation shown as completed", status)
	}
}

func TestVodkaProgressKeepsOperationsSeparate(t *testing.T) {
	d := &Desktop{}
	old := d.vodkaProgress("import", 5, "old")
	current := d.vodkaProgress("scan", 3, "current")
	old.stage(5, "stale")
	old.finish(nil)
	if status := d.VodkaOperationProgress(); status.ID != current.id || status.Status != "busy" || status.Message != "current" {
		t.Fatal(status)
	}
	current.cancel()
	current.finish(nil)
	if status := d.VodkaOperationProgress(); status.Status != "cancel" || status.Step != 1 {
		t.Fatal("cancel reported as success", status)
	}
	complete := d.vodkaProgress("import", 5, "start")
	complete.stage(4, "check")
	complete.stage(2, "earlier")
	if d.VodkaOperationProgress().Step != 4 {
		t.Fatal("step moved backwards")
	}
	complete.finish(nil)
	if status := d.VodkaOperationProgress(); status.Status != "done" || status.Step != 5 {
		t.Fatal(status)
	}
}
