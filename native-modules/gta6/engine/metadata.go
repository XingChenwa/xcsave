package xcengine

// SetSFO attaches the image's metadata to a memory-opened slot. It never edits
// the SFO or applies another user's account information to the save.
func (e *Engine) SetSFO(raw []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil {
		return
	}
	e.session.Members["sce_sys/param.sfo"] = append([]byte(nil), raw...)
	e.session.MemberNames = []string{"sce_sys/param.sfo"}
}
