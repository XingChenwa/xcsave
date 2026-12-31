package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/estival"
)

func main() { editorhost.Main(estival.Spec()) }
