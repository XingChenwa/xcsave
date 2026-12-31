// Package sfo exposes the same PSF parser used by the desktop and share service.
package sfo

import shared "xcsave/modulehub/sfo"

type Field = shared.Field
type File = shared.File

func Parse(raw []byte) (*File, error)     { return shared.Parse(raw) }
func ReadFile(path string) (*File, error) { return shared.ReadFile(path) }
