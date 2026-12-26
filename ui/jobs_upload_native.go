//go:build !js || !wasm

package ui

import "github.com/monstercameron/GoWebFrameWerks/h"

func jobsUploadFromInput(_, _ string, _ func(body string, ok bool, errMsg string)) {}
func jobsFocusByID(_ string)                                                       {}
func jobsOpenTab(_ string)                                                         {}
func jobsFocusLost() bool                                                          { return false }
func jobsFocusFirst(_ string)                                                      {}
func jobsConfirm(_ string) bool                                                    { return true }
func jobsBlur()                                                                    {}
func jobsFocusIn(_ string) bool                                                    { return false }
func jobsIsTypingTarget() bool                                                     { return false }
func jobsDragDataTransfer(_ h.Event, _ string) string                              { return "" }
