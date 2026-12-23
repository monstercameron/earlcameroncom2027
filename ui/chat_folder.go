package ui

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"hash/crc32"
	"path"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// A folder is attached as one zip, which the browser packs without
// compressing. The server reads that as it reads any archive.

const (
	folderFile  = 20 << 20 // of one file
	folderAll   = 48 << 20 // together
	folderCount = 3000
)

type folderItem struct {
	path string // in the folder
	size int64
	read func(context.Context) ([]byte, error)
}

type folder struct {
	name string
	list func(context.Context) ([]folderItem, error)
}

// folderKeeps says which files of a folder are worth sending: not what
// programs keep for themselves, and not what is too big. The shallow ones
// come first, so that what no longer fits lies deep.
func folderKeeps(l []folderItem) (keep []folderItem, left int) {
	l = slices.Clone(l)
	slices.SortStableFunc(l, func(a, b folderItem) int {
		return cmp.Or(cmp.Compare(strings.Count(a.path, "/"), strings.Count(b.path, "/")), strings.Compare(a.path, b.path))
	})
	all := int64(0)
	for _, f := range l {
		own := false
		for _, s := range strings.Split(f.path, "/") {
			own = own || strings.HasPrefix(s, ".") || slices.Contains([]string{"node_modules", "__pycache__", "Thumbs.db", "desktop.ini"}, s)
		}
		if own {
			continue
		}
		if f.size > folderFile || all+f.size > folderAll || len(keep) >= folderCount {
			left++
			continue
		}
		all += f.size + 200
		keep = append(keep, f)
	}
	return keep, left
}

type packed struct {
	name string
	data []byte
}

// storeZip writes an uncompressed zip.
func storeZip(files []packed) []byte {
	var out, dir bytes.Buffer
	le := binary.LittleEndian
	for _, f := range files {
		at := uint32(out.Len())
		var h []byte // what the file's own header and the directory share
		h = le.AppendUint16(h, 20)
		h = le.AppendUint16(h, 1<<11) // the name is UTF-8
		h = le.AppendUint16(h, 0)
		h = le.AppendUint16(h, 0)
		h = le.AppendUint16(h, 1<<5|1) // 1 January 1980
		h = le.AppendUint32(h, crc32.ChecksumIEEE(f.data))
		h = le.AppendUint32(h, uint32(len(f.data)))
		h = le.AppendUint32(h, uint32(len(f.data)))
		h = le.AppendUint16(h, uint16(len(f.name)))
		h = le.AppendUint16(h, 0)
		out.WriteString("PK\x03\x04")
		out.Write(h)
		out.WriteString(f.name)
		out.Write(f.data)
		dir.WriteString("PK\x01\x02\x14\x00")
		dir.Write(h)
		dir.Write(make([]byte, 10))
		dir.Write(le.AppendUint32(nil, at))
		dir.WriteString(f.name)
	}
	at, n := uint32(out.Len()), uint32(dir.Len())
	out.Write(dir.Bytes())
	end := []byte("PK\x05\x06\x00\x00\x00\x00")
	end = le.AppendUint16(end, uint16(len(files)))
	end = le.AppendUint16(end, uint16(len(files)))
	end = le.AppendUint32(end, n)
	end = le.AppendUint32(end, at)
	out.Write(append(end, 0, 0))
	return out.Bytes()
}

// attachFolder packs a folder and uploads it.
func (c *chatState) attachFolder(d folder, fields map[string]string, add func(ChatFile)) {
	c.upload.Update(func(n int) int { return n + 1 })
	app.Go(c.ctx, func(ctx context.Context) {
		defer c.upload.Update(func(n int) int { return n - 1 })
		l, err := d.list(ctx)
		if err != nil {
			c.problem.Set(d.name + ": the folder couldn't be read.")
			return
		}
		keep, left := folderKeeps(l)
		var files []packed
		for _, f := range keep {
			b, err := f.read(ctx)
			if err != nil { // gone, or not ours to read
				left++
				continue
			}
			files = append(files, packed{f.path, b})
		}
		if len(files) == 0 {
			c.problem.Set("There is nothing to read in the folder " + d.name + ".")
			return
		}
		b := storeZip(files)
		v, err := ChatAttach.Call(ctx, rpc.MultipartFile{Field: "file", Filename: cmp.Or(path.Base(d.name), "folder") + ".zip", ContentType: "application/zip", Size: int64(len(b)), Body: bytes.NewReader(b)}, fields, nil)
		if err != nil {
			c.problem.Set(d.name + ": " + messageOf(err))
			return
		}
		add(v)
		s := count(len(files), "file") + " of the folder " + d.name + " added."
		if left > 0 {
			s += " " + count(left, "file") + " left out: too big, or too many."
		}
		c.say(s)
	})
}
