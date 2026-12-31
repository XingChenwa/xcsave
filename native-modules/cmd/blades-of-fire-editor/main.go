package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/blades"
)

func main() { editorhost.Main(blades.Spec()) }
