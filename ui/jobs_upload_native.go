//go:build !js || !wasm

package ui

import "github.com/monstercameron/GoWebFrameWerks/h"

func jobsUploadFromInput(_, _ string, _ func(body string, ok bool, errMsg string)) {}
func jobsFocusByID(_ string)                                                       {}
func jobsOpenTab(_ string)                                                         {}
func jobsBlur()                                                                    {}
func jobsIsTypingTarget() bool                                                     { return false }
func jobsDragDataTransfer(_ h.Event, _ string) string                              { return "" }
