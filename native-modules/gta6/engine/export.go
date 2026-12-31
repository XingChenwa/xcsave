package xcengine

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
)

// Format reports the container of the opened save: "zip" for a decrypted save
// pack, "jsav" for a single story file.
func (e *Engine) Format() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session != nil && e.session.IsZip {
		return "zip"
	}
	return "jsav"
}

// ExportWhole writes the save in its original container format. A zip pack is
// rebuilt with every original member (chives.dat, chives.json, param.sfo,
// keystone, ...) in the same order, compression method and timestamp, with only
// the edited slot files replaced. A single JSAV is written as-is.
func (e *Engine) ExportWhole(slotName, out string) (map[string]any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil {
		return nil, newErr("not_open")
	}
	slot, err := e.session.FindSlot(slotName)
	if err != nil {
		return nil, err
	}
	format := "jsav"
	var data []byte
	if e.session.IsZip {
		data, err = e.zipBytesLocked()
		if err != nil {
			return nil, err
		}
		format = "zip"
	} else {
		data, err = e.slotBytesForExportLocked(slot)
		if err != nil {
			return nil, err
		}
	}
	if err := writeFileAtomic(out, data); err != nil {
		return nil, newErr("io_error", err.Error())
	}
	return map[string]any{"ok": true, "bytes": len(data), "path": out, "format": format}, nil
}

// slotBytesForExportLocked returns the current bytes of a slot, flushing any
// pending tree edits first.
func (e *Engine) slotBytesForExportLocked(slot *Slot) ([]byte, error) {
	if state, ok := e.states[slot.Name]; ok && state != nil && state.tree != nil {
		data, err := state.tree.Encode()
		if err != nil {
			return nil, err
		}
		slot.Bytes = data
		return data, nil
	}
	return slot.Bytes, nil
}

// zipBytesLocked rebuilds the original zip container from the recorded members.
func (e *Engine) zipBytesLocked() ([]byte, error) {
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for _, entry := range e.session.zipEntries {
		header := &zip.FileHeader{
			Name:     entry.Name,
			Method:   entry.Method,
			Modified: entry.Modified,
		}
		if entry.IsDir {
			header.Method = zip.Store
		}
		if entry.Mode != 0 {
			header.SetMode(entry.Mode)
		}
		w, err := writer.CreateHeader(header)
		if err != nil {
			return nil, newErr("zip_error", err.Error())
		}
		if entry.IsDir {
			continue
		}
		data := entry.Data
		if entry.Slot != nil {
			encoded, err := e.slotBytesForExportLocked(entry.Slot)
			if err != nil {
				return nil, err
			}
			data = encoded
		}
		if _, err := w.Write(data); err != nil {
			return nil, newErr("zip_error", err.Error())
		}
	}
	if err := writer.Close(); err != nil {
		return nil, newErr("zip_error", err.Error())
	}
	return buf.Bytes(), nil
}

// writeFileAtomic writes data to a temporary file next to out and renames it
// into place, so an interrupted export never leaves a half-written save.
func writeFileAtomic(out string, data []byte) error {
	dir := filepath.Dir(out)
	tmp, err := os.CreateTemp(dir, ".xc-export-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, out)
}
