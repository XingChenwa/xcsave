package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/sonic"
)

func main() { editorhost.Main(sonic.Spec()) }
