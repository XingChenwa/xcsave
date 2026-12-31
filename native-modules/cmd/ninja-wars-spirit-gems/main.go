package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/ninjawars"
)

func main() { editorhost.Main(ninjawars.Spec()) }
