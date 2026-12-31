package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/berserk"
)

func main() { editorhost.Main(berserk.Spec()) }
