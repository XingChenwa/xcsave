package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/tsushima"
)

func main() { editorhost.Main(tsushima.Spec()) }
