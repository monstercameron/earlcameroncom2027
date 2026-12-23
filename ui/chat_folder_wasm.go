//go:build js && wasm

package ui

import (
	"context"
	"strings"
	"syscall/js"
)

func jsFile(name string, f js.Value) folderItem {
	return folderItem{path: name, size: int64(f.Get("size").Float()), read: func(ctx context.Context) ([]byte, error) {
		v, err := await(ctx, f.Call("arrayBuffer"))
		if err != nil {
			return nil, err
		}
		a := js.Global().Get("Uint8Array").New(v)
		b := make([]byte, a.Length())
		js.CopyBytesToGo(b, a)
		return b, nil
	}}
}

func canPickFolder() bool {
	return js.Global().Get("Reflect").Call("has", js.Global().Get("HTMLInputElement").Get("prototype"), "webkitdirectory").Bool()
}

// pickFolder lets the owner choose a folder.
func pickFolder(ctx context.Context, fn func(folder)) {
	in := js.Global().Get("document").Call("createElement", "input")
	in.Set("type", "file")
	in.Set("webkitdirectory", true)
	on(ctx, in, "change", func(js.Value) {
		files, name := in.Get("files"), ""
		var l []folderItem
		for i := range files.Length() {
			f := files.Index(i)
			dir, rest, ok := strings.Cut(f.Get("webkitRelativePath").String(), "/")
			if !ok {
				dir, rest = "", f.Get("name").String()
			}
			if name == "" {
				name = dir
			}
			l = append(l, jsFile(rest, f))
		}
		if len(l) > 0 {
			fn(folder{name, func(context.Context) ([]folderItem, error) { return l, nil }})
		}
	})
	in.Call("click")
}

// droppedFolders are the folders in what is being dropped. They have to be
// asked for while the drop is handled; reading them can wait.
func droppedFolders() (out []folder) {
	e := js.Global().Get("event")
	if e.IsUndefined() || e.Get("dataTransfer").IsUndefined() || e.Get("dataTransfer").IsNull() {
		return nil
	}
	items := e.Get("dataTransfer").Get("items")
	for i := range items.Length() {
		it := items.Index(i)
		if it.Get("webkitGetAsEntry").IsUndefined() {
			continue
		}
		if d := it.Call("webkitGetAsEntry"); !d.IsNull() && !d.IsUndefined() && d.Get("isDirectory").Bool() {
			out = append(out, folder{d.Get("name").String(), func(ctx context.Context) ([]folderItem, error) {
				var l []folderItem
				err := walkEntry(ctx, d, "", &l)
				return l, err
			}})
		}
	}
	return out
}

// called turns a method that takes two callbacks into a promise.
func called(ctx context.Context, v js.Value, method string) (js.Value, error) {
	f := js.FuncOf(func(_ js.Value, a []js.Value) any { v.Call(method, a[0], a[1]); return nil })
	defer f.Release()
	return await(ctx, js.Global().Get("Promise").New(f))
}

func walkEntry(ctx context.Context, dir js.Value, at string, out *[]folderItem) error {
	r := dir.Call("createReader")
	for {
		l, err := called(ctx, r, "readEntries") // a hundred at a time
		if err != nil {
			return err
		}
		if l.Length() == 0 {
			return nil
		}
		for i := range l.Length() {
			e := l.Index(i)
			name := e.Get("name").String()
			if strings.HasPrefix(name, ".") || name == "node_modules" || len(*out) > 4*folderCount {
				continue
			}
			if e.Get("isDirectory").Bool() {
				if err := walkEntry(ctx, e, at+name+"/", out); err != nil {
					return err
				}
				continue
			}
			f, err := called(ctx, e, "file")
			if err != nil {
				continue
			}
			*out = append(*out, jsFile(at+name, f))
		}
	}
}
