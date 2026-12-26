//go:build !js || !wasm

package ui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/earlcameroncom2027/watch"
)

// watchRuntime is the browser's half of a room. The server draws the page
// without one, so here it does nothing.
type watchRuntime struct{}

func newWatchRuntime(*watchRoomState) *watchRuntime { return &watchRuntime{} }

func (*watchRuntime) MountStage(*h.ElRef)                  {}
func (*watchRuntime) Start(context.Context)                {}
func (*watchRuntime) Destroy()                             {}
func (*watchRuntime) SendCommand(watch.RoomCommand)        {}
func (*watchRuntime) SendChat(watch.RoomCommand, func())   {}
func (*watchRuntime) JoinRoom(_, _ string, _ func(string)) {}
func (*watchRuntime) Leave(func())                         {}
func (*watchRuntime) CloseRoom(func())                     {}
func (*watchRuntime) PressPlay()                           {}
func (*watchRuntime) CatchUp()                             {}
func (*watchRuntime) HoldLocal()                           {}
func (*watchRuntime) EnableSound()                         {}
func (*watchRuntime) ToggleMute()                          {}
func (*watchRuntime) SetVolume(float64)                    {}
func (*watchRuntime) Scrub(float64)                        {}
func (*watchRuntime) SeekTo(float64)                       {}
func (*watchRuntime) SeekBy(float64)                       {}
func (*watchRuntime) Fail(string)                          {}
func (*watchRuntime) SendThen(watch.RoomCommand, func(string)) {
}
func (*watchRuntime) ToggleFullscreen()                   {}
func (*watchRuntime) Poke()                               {}
func (*watchRuntime) TapStage()                           {}
func (*watchRuntime) SetQuality(string)                   {}
func (*watchRuntime) SetLitePref(string)                  {}
func (*watchRuntime) SetChime(bool)                       {}
func (*watchRuntime) SetOverlays(bool)                    {}
func (*watchRuntime) SetPanel(bool)                       {}
func (*watchRuntime) UpdateSubSettings(watchSubSettings)  {}
func (*watchRuntime) Typing(bool)                         {}
func (*watchRuntime) ScrollChat(int64)                    {}
func (*watchRuntime) LoadLibrary()                        {}
func (*watchRuntime) RescanLibrary()                      {}
func (*watchRuntime) DeleteMedia(string)                  {}
func (*watchRuntime) AddYouTube(_ string, _ func(string)) {}
func (*watchRuntime) Details(string, bool)                {}
func (*watchRuntime) ForgetDetails()                      {}
func (*watchRuntime) ReloadMedia()                        {}
func (*watchRuntime) ReconnectNow()                       {}
func (*watchRuntime) DeleteSubtitle(string, int)          {}
func (*watchRuntime) AddUploads([]device.File)            {}
func (*watchRuntime) DropUpload(string)                   {}
func (*watchRuntime) RetryUpload(string)                  {}
func (*watchRuntime) PickSubtitle(string)                 {}

func watchFetchStatus(string, func(watch.LobbyStatus, error)) {}
func watchOpenWaitingSSE(func()) func()                       { return func() {} }
func watchLobbySetLock(bool, func(bool, string))              {}
func watchLobbyCloseRoom(string, func(string))                {}
func watchLobbyJoin(_, _, _ string, _ func(_, _ string))      {}
func watchLobbyCreate(_, _, _ string, _ bool, _ watch.ControlMode, _ func(_, _ string)) {
}
func watchCopyText(string, func(bool))            {}
func watchCanShare() bool                         { return false }
func watchShareLink(_, _ string, _ func(string))  {}
func watchCoarse() bool                           { return false }
func watchOrigin() string                         { return "" }
func watchSavedName(bool) string                  { return "" }
func watchSaveName(bool, string)                  {}
func watchSetCSSVars(*h.ElRef, map[string]string) {}
func watchSetCSSVar(*h.ElRef, string, string)     {}
func watchDocHidden() bool                        { return false }
func watchSetValue(*h.ElRef, string)              {}
func watchFocus(string)                           {}
func watchInside(h.Event, string) bool            { return false }
