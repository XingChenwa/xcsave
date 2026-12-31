package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/mordor"
)

func main() { editorhost.Main(mordor.Spec()) }
