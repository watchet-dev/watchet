package sftp

import (
	"context"
	"errors"
	"io"
)

// File reads a file with several reads in flight. It follows http.ServeContent: a seek costs nothing until the next
// read, and end is where the caller will most likely stop.
type File struct {
	ctx    context.Context
	client *Client
	handle string
	info   Info
	// end is a hint; a read past it goes on to the end of the file.
	offset, end int64
	ahead       []*request
	asked       []int64
	next        int64
	chunk       []byte
	closed      bool
}

// Open opens a file for reading; end gives, for its size, where reading will stop. ctx covers every read.
func (c *Client) Open(ctx context.Context, name string, end func(size int64) int64) (*File, error) {
	handle, err := c.openHandle(ctx, packetOpen, path(name).u32(openRead).u32(0).data)
	if err != nil {
		return nil, err
	}
	info, err := c.info(ctx, packetFstat, handle)
	if err != nil {
		return nil, errors.Join(err, c.closeHandle(ctx, handle))
	}
	return &File{ctx: ctx, client: c, handle: handle, info: info, end: min(info.Size, max(0, end(info.Size)))}, nil
}

// Info is the file as it was when it was opened.
func (f *File) Info() Info { return f.info }

func (f *File) Read(p []byte) (int, error) {
	if len(f.chunk) == 0 {
		if f.offset >= f.info.Size {
			return 0, io.EOF
		}
		if len(p) == 0 {
			return 0, nil
		}
		if err := f.fetch(); err != nil {
			return 0, err
		}
	}
	n := copy(p, f.chunk)
	f.chunk = f.chunk[n:]
	f.offset += int64(n)
	return n, nil
}

// fetch waits for the chunk at the offset and keeps the window full.
func (f *File) fetch() error {
	to := f.info.Size
	if f.offset < f.end {
		to = f.end
	}
	if len(f.ahead) == 0 {
		f.next = f.offset
	}
	for len(f.ahead) < window && f.next < to {
		n := min(to-f.next, chunkBytes)
		r, err := f.client.start(f.ctx, packetRead, path(f.handle).u64(uint64(f.next)).u32(uint32(n)).data) // #nosec G115 -- Both are not negative.
		if err != nil {
			return err
		}
		f.ahead, f.asked = append(f.ahead, r), append(f.asked, n)
		f.next += n
	}
	a, err := f.client.wait(f.ctx, f.ahead[0])
	if err != nil {
		return err
	}
	asked := f.asked[0]
	f.ahead, f.asked = f.ahead[1:], f.asked[1:]
	if a.kind == packetStatus {
		code := a.u32()
		if a.bad || code == statusOK {
			return f.client.malformed()
		}
		if code == statusEOF {
			return io.ErrUnexpectedEOF
		}
		return statusError(code)
	}
	if a, err = f.client.expect(a, packetData); err != nil {
		return err
	}
	data := a.bytes()
	if a.bad || len(data) == 0 || int64(len(data)) > asked {
		return f.client.malformed()
	}
	f.chunk = data
	if int64(len(data)) < asked {
		// The requests in flight start after a gap: ask again from where the data ended.
		f.ahead, f.asked = nil, nil
	}
	return nil
}

// Seek moves the offset; requests in flight for another place are given up.
func (f *File) Seek(offset int64, whence int) (int64, error) {
	next := offset
	switch whence {
	case io.SeekCurrent:
		next += f.offset
	case io.SeekEnd:
		next += f.info.Size
	}
	if next < 0 {
		return 0, errors.New("negative position")
	}
	if next != f.offset {
		f.offset, f.chunk, f.ahead, f.asked = next, nil, nil, nil
	}
	return next, nil
}

// Close closes the file on the server.
func (f *File) Close() error {
	if f.closed {
		return nil
	}
	f.closed = true
	return f.client.closeHandle(f.ctx, f.handle)
}
