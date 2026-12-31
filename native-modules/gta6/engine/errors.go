package xcengine

// EngineError mirrors the Dart EngineException codes so callers (and the
// frontend) keep seeing the same machine-readable error names.
type EngineError struct {
	Code   string
	Detail string
}

func (e *EngineError) Error() string {
	if e.Detail != "" {
		return e.Code + ": " + e.Detail
	}
	return e.Code
}

func newErr(code string, detail ...string) error {
	if len(detail) > 0 && detail[0] != "" {
		return &EngineError{Code: code, Detail: detail[0]}
	}
	return &EngineError{Code: code}
}

func isLayoutChanged(err error) bool {
	e, ok := err.(*EngineError)
	return ok && e.Code == "layout_changed"
}
