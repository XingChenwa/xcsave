package main

import (
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/migrations/astro"
)

func main() { editorhost.Main(astro.Spec()) }
