package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/cricket"
)

func main() { editorhost.Main(cricket.Spec()) }
