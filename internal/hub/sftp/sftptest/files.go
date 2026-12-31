package sftptest

import (
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	statusOK      = 0
	statusEOF     = 1
	statusMissing = 2
	statusDenied  = 3
	statusFailure = 4
)

type handle struct {
	file    *os.File
	entries []fs.DirEntry
	dir     string
}

// files is one SFTP version 3 session.
type files struct {
	server *Server
	open   map[string]*handle
	next   int
	in     []byte
}

func (f *files) run(rw io.ReadWriter) {
	defer func() {
		for _, h := range f.open {
			if h.file != nil {
				_ = h.file.Close()
			}
		}
	}()
	for {
		var size [4]byte
		if _, err := io.ReadFull(rw, size[:]); err != nil {
			return
		}
		f.in = make([]byte, binary.BigEndian.Uint32(size[:]))
		if _, err := io.ReadFull(rw, f.in); err != nil {
			return
		}
		behavior := f.server.now()
		if behavior.Silent {
			continue
		}
		out := f.answer(behavior)
		if behavior.Garbage {
			out = []byte{104, 0, 0, 0, 1}
		}
		if _, err := rw.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(out))), out...)); err != nil { // #nosec G115 -- Test data.
			return
		}
	}
}

func (f *files) u32() uint32 {
	v := binary.BigEndian.Uint32(f.in)
	f.in = f.in[4:]
	return v
}

func (f *files) u64() uint64 { return uint64(f.u32())<<32 | uint64(f.u32()) }

func (f *files) text() string {
	n := f.u32()
	v := string(f.in[:n])
	f.in = f.in[n:]
	return v
}

func (f *files) path() string {
	name := f.text()
	return filepath.Join(f.server.Dir, filepath.Join("/", name))
}

func text(b []byte, s string) []byte {
	return append(binary.BigEndian.AppendUint32(b, uint32(len(s))), s...) // #nosec G115 -- Test data.
}

func (f *files) attrs(b []byte, info fs.FileInfo) []byte {
	mode := uint32(info.Mode().Perm())
	switch {
	case info.IsDir():
		mode |= 0o040000
	case info.Mode().IsRegular():
		mode |= 0o100000
	default:
		mode |= 0o120000
	}
	if f.server.now().NoTypes {
		mode &= 0o777
	}
	at := uint32(info.ModTime().Unix()) // #nosec G115 -- Test data.
	b = binary.BigEndian.AppendUint32(b, 1|4|8)
	b = binary.BigEndian.AppendUint64(b, uint64(info.Size())) // #nosec G115 -- Test data.
	for _, v := range []uint32{mode, at, at} {
		b = binary.BigEndian.AppendUint32(b, v)
	}
	return b
}

func (f *files) answer(behavior Behavior) []byte {
	kind := f.in[0]
	f.in = f.in[1:]
	if kind == 1 {
		out := []byte{2, 0, 0, 0, 3}
		out = text(text(out, "fsync@openssh.com"), "1")
		if !behavior.NoSpaceInfo {
			out = text(text(out, "statvfs@openssh.com"), "2")
		}
		return out
	}
	id := binary.BigEndian.AppendUint32(nil, f.u32())
	body, code := f.handle(kind, behavior)
	if body != nil {
		return append(append(body[:1:1], id...), body[1:]...)
	}
	out := append([]byte{101}, id...)
	out = binary.BigEndian.AppendUint32(out, code)
	return text(text(out, "a text only the server knows"), "")
}

func status(err error) ([]byte, uint32) {
	switch {
	case err == nil:
		return nil, statusOK
	case errors.Is(err, fs.ErrNotExist):
		return nil, statusMissing
	case errors.Is(err, fs.ErrPermission):
		return nil, statusDenied
	}
	return nil, statusFailure
}

func (f *files) opened(h *handle) []byte {
	f.next++
	name := strconv.Itoa(f.next)
	f.open[name] = h
	return text([]byte{102}, name)
}

// handle does one request: a body with its kind first, or a status code.
func (f *files) handle(kind byte, behavior Behavior) ([]byte, uint32) {
	changes := map[byte]bool{6: true, 13: true, 14: true, 15: true, 18: true}
	if behavior.ReadOnly && changes[kind] {
		return nil, statusDenied
	}
	switch kind {
	case 3:
		name, flags := f.path(), f.u32()
		mode := os.O_RDONLY
		if flags&2 != 0 {
			if behavior.ReadOnly {
				return nil, statusDenied
			}
			mode = os.O_RDWR | os.O_CREATE | os.O_EXCL
		}
		file, err := os.OpenFile(name, mode, 0o600) // #nosec G304 -- Under the test's folder.
		if err != nil {
			return status(err)
		}
		return f.opened(&handle{file: file}), 0
	case 4:
		name := f.text()
		h := f.open[name]
		delete(f.open, name)
		if h == nil {
			return nil, statusFailure
		}
		if h.file != nil {
			return status(h.file.Close())
		}
		return nil, statusOK
	case 5:
		return f.read(behavior)
	case 6:
		h, offset := f.open[f.text()], f.u64()
		if behavior.Full {
			return nil, statusFailure
		}
		_, err := h.file.WriteAt([]byte(f.text()), int64(offset)) // #nosec G115 -- Test data.
		return status(err)
	case 7, 8:
		var info fs.FileInfo
		var err error
		if kind == 7 {
			info, err = os.Lstat(f.path())
		} else {
			info, err = f.open[f.text()].file.Stat()
		}
		if err != nil {
			return status(err)
		}
		return f.attrs([]byte{105}, info), 0
	case 10:
		h := f.open[f.text()]
		f.u32()
		f.u32()
		at := time.Unix(int64(f.u32()), 0)
		return status(os.Chtimes(h.file.Name(), at, at))
	case 11:
		dir := f.path()
		if behavior.Listing != nil {
			behavior.Listing(dir)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return status(err)
		}
		return f.opened(&handle{entries: entries, dir: dir}), 0
	case 12:
		return f.readDir()
	case 13:
		return status(os.Remove(f.path()))
	case 14:
		return status(os.Mkdir(f.path(), 0o700))
	case 15:
		return status(os.Remove(f.path()))
	case 18:
		from, to := f.path(), f.path()
		if _, err := os.Lstat(to); err == nil {
			return nil, statusFailure
		}
		return status(os.Rename(from, to))
	case 200:
		return f.extended(behavior)
	}
	return nil, 8
}

func (f *files) read(behavior Behavior) ([]byte, uint32) {
	h, offset, n := f.open[f.text()], f.u64(), f.u32()
	if behavior.ShortReads && n > 1 {
		n /= 2
	}
	if behavior.LongReads && offset > 0 {
		n *= 4
	}
	data := make([]byte, n)
	got, err := h.file.ReadAt(data, int64(offset)) // #nosec G115 -- Test data.
	if got == 0 && errors.Is(err, io.EOF) {
		return nil, statusEOF
	}
	return text([]byte{103}, string(data[:got])), 0
}

// readDir answers with the next entries that are still there. Like OpenSSH's server it never sends a list without a name.
func (f *files) readDir() ([]byte, uint32) {
	h := f.open[f.text()]
	count := uint32(0)
	var body []byte
	for len(h.entries) > 0 && count < 50 {
		entry := h.entries[0]
		h.entries = h.entries[1:]
		info, err := os.Lstat(filepath.Join(h.dir, entry.Name()))
		if err != nil {
			continue
		}
		count++
		body = f.attrs(text(text(body, entry.Name()), "-rw------- "+entry.Name()), info)
	}
	if count == 0 {
		return nil, statusEOF
	}
	return append(binary.BigEndian.AppendUint32([]byte{104}, count), body...), 0
}

func (f *files) extended(behavior Behavior) ([]byte, uint32) {
	switch f.text() {
	case "fsync@openssh.com":
		return status(f.open[f.text()].file.Sync())
	case "statvfs@openssh.com":
		const block = 4096
		out := []byte{201}
		total, free := uint64(behavior.TotalBytes/block), uint64(behavior.FreeBytes/block) // #nosec G115 -- Test data.
		for _, v := range []uint64{block, block, total, free, free, 1000, 900, 900, 1, 0, 255} {
			out = binary.BigEndian.AppendUint64(out, v)
		}
		return out, 0
	}
	return nil, 8
}
