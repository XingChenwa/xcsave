package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/sackboy"
)

func main() { editorhost.Main(sackboy.Spec()) }
