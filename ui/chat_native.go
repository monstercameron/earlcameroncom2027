//go:build !js || !wasm

package ui

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// The browser's part of the chat page; on the server there is nothing to do.

func touchOnly() bool                                     { return false }
func keepFolds(string)                                    {}
func boxAtEnd() bool                                      { return false }
func boxToEnd()                                           {}
func chatHooks(context.Context, *chatState)               {}
func leaveFor(string) bool                                { return false }
func notifyReply(string, string) bool                     { return false }
func onVisible(context.Context, func(bool))               {}
func onOnline(context.Context, func())                    {}
func pushOn(context.Context) bool                         { return false }
func pushStart(context.Context) error                     { return nil }
func pushOff(context.Context) error                       { return nil }
func askNotify(func(bool))                                {}
func download(string)                                     {}
func openTab(string)                                      {}
func frameSave(string, string) bool                       { return false }
func frameNotes(string, []ChatRemark)                     {}
func frameDo(string, string, bool)                        {}
func menuOpen() bool                                      { return false }
func wide() bool                                          { return false }
func printFrom(string)                                    {}
func pageOrigin() string                                  { return "" }
func localZone() string                                   { return "UTC" }
func canSpeak() bool                                      { return false }
func keepSpeechHere(bool)                                 {}
func speak(string, string, string, float64, bool, func()) {}
func voices(context.Context, func([]kit.Option))          {}
func deviceMode(context.Context, func(string))            {}
func hush()                                               {}
func warmVoice()                                          {}
func fieldMics(context.Context, *chatState)               {}
func microphoneOn() bool                                  { return false }
func hasMicrophone() bool                                 { return false }
func keepOwn(ownSpeech, func(bool), func(string))         {}
func ownHears(string) bool                                { return false }
func writeDown(context.Context, device.File, func(float64), func(float64, string)) error {
	return errNoBrowser
}
func whereAmI(func(lat, lon float64, problem string))                        {}
func canListen() bool                                                        { return false }
func listen(hearing)                                                         {}
func canTranscribe() bool                                                    { return false }
func canSee(bool) bool                                                       { return false }
func keepLocal(string, string)                                               {}
func keptLocal(string) string                                                { return "" }
func forgetLocal(string)                                                     {}
func onLeave(context.Context, func())                                        {}
func codeKeys(context.Context, *h.ElRef, string, *rx.Signal[string], func()) {}
func lightUp(string, string, int, bool) bool                                 { return false }
func leaveSound()                                                            {}
func holdSpeech(bool)                                                        {}
func stopListening()                                                         {}
func pastesText(h.Event) bool                                                { return false }
func droppedFolders() []folder                                               { return nil }
func canPickFolder() bool                                                    { return false }
func pickFolder(context.Context, func(folder))                               {}

func watchRows(context.Context, *h.ElRef, func([]rowRect)) func(context.Context, *h.ElRef) {
	return func(context.Context, *h.ElRef) {}
}
func rowsInUse(*h.ElRef) (string, bool) { return "", false }
func nextFrame(func())                  {}

func elText(*h.ElRef, string) string                           { return "" }
func tableCells(*h.ElRef) [][]string                           { return nil }
func flash(*h.ElRef, string)                                   {}
func saveText(string, string, string)                          {}
func savePicture(string, string, func(bool))                   {}
func fullScreen(string)                                        {}
func richDo(*h.ElRef, string, string)                          {}
func richTable(*h.ElRef, string) bool                          { return false }
func richFiles(context.Context, *h.ElRef, func([]device.File)) {}
func keepSelection() func()                                    { return func() {} }
func markNotes(context.Context, *h.ElRef, []string)            {}
func saidAt(*h.ElRef) string                                   { return "" }
func showPlace(context.Context, *h.ElRef, int, string)         {}
func richText(context.Context, *h.ElRef, []string, []string, func()) func() string {
	return func() string { return "" }
}
func speakIn(string, string, float64) {}

var errNoBrowser = errors.New("only in a browser")

type reel struct{}

func openReel(context.Context, device.File) (*reel, error) { return nil, errNoBrowser }
func (r *reel) close()                                     {}
func (r *reel) length() float64                            { return 0 }
func (r *reel) at() float64                                { return 0 }
func (r *reel) over() bool                                 { return true }
func (r *reel) film() bool                                 { return false }
func (r *reel) play(context.Context) (any, error)          { return nil, errNoBrowser }
func (r *reel) still(context.Context, float64) (rpc.MultipartFile, error) {
	return rpc.MultipartFile{}, errNoBrowser
}

type eye struct{}

func openEye(context.Context, bool, bool, func()) (*eye, error)       { return nil, errNoBrowser }
func (v *eye) close()                                                 {}
func (v *eye) show(*h.ElRef)                                          {}
func boardOn(context.Context, *h.ElRef, *board, string, func(string)) {}
func boardPicture(context.Context, *h.ElRef, *board) (rpc.MultipartFile, error) {
	return rpc.MultipartFile{}, errNoBrowser
}
func (v *eye) glance(last []byte) ([]byte, bool) { return last, false }

func (v *eye) snap(context.Context) (rpc.MultipartFile, error) {
	return rpc.MultipartFile{}, errNoBrowser
}
func chime()                   {}
func keepAwake(bool)           {}
func frameFocused(string) bool { return false }

func shutMenus() {}
