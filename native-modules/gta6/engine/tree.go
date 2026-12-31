package xcengine

// Tree layers a mutable block cache over a Document: blocks are decoded on
// first touch and Encode() diffs them back into token edits so untouched bytes
// (and untouched blocks) are preserved exactly.
type Tree struct {
	Document *Document
	ReadOnly bool
	blocks   map[uint32]any
}

func NewTree(raw []byte, readOnly bool) (*Tree, error) {
	doc, err := NewDocument(raw, !readOnly)
	if err != nil {
		return nil, err
	}
	return &Tree{Document: doc, ReadOnly: readOnly, blocks: map[uint32]any{}}, nil
}

func (t *Tree) Has(id uint32) bool { return t.Document.Has(id) }

func (t *Tree) Block(id uint32) (any, error) {
	if value, ok := t.blocks[id]; ok {
		return value, nil
	}
	section, err := t.Document.Section(id)
	if err != nil {
		return nil, err
	}
	var value any
	if t.ReadOnly {
		value, err = parseJSONValue(section.Raw)
		if err != nil {
			return nil, err
		}
	} else {
		tk, err := section.Tokens()
		if err != nil {
			return nil, err
		}
		value = cloneValue(tk.value)
	}
	t.blocks[id] = value
	return value, nil
}

func (t *Tree) Payload(id uint32) (any, error) {
	block, err := t.Block(id)
	if err != nil {
		return nil, err
	}
	return at(block, "$0x7a47cb05", saveKey(id))
}

func (t *Tree) Encode() ([]byte, error) {
	if t.ReadOnly {
		return nil, newErr("read_only")
	}
	t.Document.ClearChanges()
	for id, after := range t.blocks {
		section, err := t.Document.Section(id)
		if err != nil {
			return nil, err
		}
		tk, err := section.Tokens()
		if err != nil {
			return nil, err
		}
		if err := t.diff(id, nil, tk.value, after); err != nil {
			return nil, err
		}
	}
	return t.Document.Encode()
}

func (t *Tree) diff(block uint32, path []any, before, after any) error {
	if sameToken(before, after) {
		return nil
	}
	if bm, ok := before.(map[string]any); ok {
		if am, ok := after.(map[string]any); ok {
			removed := false
			for k := range bm {
				if _, has := am[k]; !has {
					removed = true
					break
				}
			}
			if !removed {
				for k, bv := range bm {
					if err := t.diff(block, appendPath(path, k), bv, am[k]); err != nil {
						return err
					}
				}
				var added []string
				seen := map[string]bool{}
				for _, k := range dartMapKeyOrder(am) {
					if _, has := bm[k]; !has {
						added = append(added, k)
						seen[k] = true
					}
				}
				for k := range am {
					if _, has := bm[k]; !has && !seen[k] {
						added = append(added, k)
						seen[k] = true
					}
				}
				if len(added) > 0 {
					entries := make([]ObjectEntry, 0, len(added))
					for _, k := range added {
						entries = append(entries, ObjectEntry{Key: k, Value: am[k]})
					}
					return t.Document.Replace(block, path, ObjectAppend{Entries: entries}, nil, false)
				}
				return nil
			}
		}
	}
	if bl, ok := before.([]any); ok {
		if al, ok := after.([]any); ok && len(bl) == len(al) {
			for i := range bl {
				if err := t.diff(block, appendPath(path, i), bl[i], al[i]); err != nil {
					return err
				}
			}
			return nil
		}
	}
	if !valuesEqual(before, after) {
		return t.Document.Replace(block, path, after, nil, false)
	}
	return nil
}
