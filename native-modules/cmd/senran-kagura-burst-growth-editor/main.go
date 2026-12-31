package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/burst"
)

func main() { editorhost.Main(burst.Spec()) }
