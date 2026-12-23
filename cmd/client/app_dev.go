//go:build js && wasm && !production

package main

import "github.com/monstercameron/earlcameroncom2027/ui"

// In development one bundle holds the whole site.
var newApp = ui.NewApp
