package sftp

import (
	"context"
	"errors"
	"io"
	"math"
	"time"
)

const (
	chunkBytes = 32 << 10
	// window is how many reads or writes of one file are in flight (S19-SSH-4).
	window = 32
	// maxReadAnswer is a chunk with its kind, id and length.
	maxReadAnswer = chunkBytes + 9
	// maxEntries bounds a directory (S19-SSH-5).
	maxEntries = 1_000_000

	fileMode   = 0o600
	folderMode = 0o700
)

func path(name string) *encoder { return (&encoder{}).text(name) }

// Stat tells of a file or folder without following a link.
func (c *Client) Stat(ctx context.Context, name string) (Info, error) {
	return c.info(ctx, packetLstat, name)
}

func (c *Client) info(ctx context.Context, kind byte, target string) (Info, error) {
	a, err := c.call(ctx, kind, path(target).data)
	if err != nil {
		return Info{}, err
	}
	if a, err = c.expect(a, packetAttrs); err != nil {
		return Info{}, err
	}
	info := a.attrs()
	if a.bad {
		return Info{}, c.malformed()
	}
	return info, nil
}

// Remove deletes a file.
func (c *Client) Remove(ctx context.Context, name string) error {
	return c.do(ctx, packetRemove, path(name).data)
}

// Mkdir creates a folder that only its owner may open.
func (c *Client) Mkdir(ctx context.Context, name string) error {
	return c.do(ctx, packetMkdir, path(name).u32(attrPermission).u32(folderMode).data)
}

// Rmdir deletes an empty folder.
func (c *Client) Rmdir(ctx context.Context, name string) error {
	return c.do(ctx, packetRmdir, path(name).data)
}

// Rename moves a file; a server fails it when the new name exists.
func (c *Client) Rename(ctx context.Context, from, to string) error {
	return c.do(ctx, packetRename, path(from).text(to).data)
}

// ReadDir visits the entries of a folder as the server sends them, without "." and "..".
func (c *Client) ReadDir(ctx context.Context, name string, visit func(name string, info Info) error) error {
	handle, err := c.openHandle(ctx, packetOpendir, path(name).data)
	if err != nil {
		return err
	}
	defer func() { _ = c.closeHandle(ctx, handle) }()
	seen := 0
	for {
		a, err := c.call(ctx, packetReaddir, path(handle).data)
		if err != nil {
			return err
		}
		if a.kind == packetStatus {
			code := a.u32()
			switch {
			case a.bad || code == statusOK:
				return c.malformed()
			case code == statusEOF:
				return nil
			}
			return statusError(code)
		}
		if a, err = c.expect(a, packetName); err != nil {
			return err
		}
		n := a.u32()
		if n == 0 {
			return c.malformed()
		}
		for ; n > 0; n-- {
			entry := string(a.bytes())
			a.bytes() // The line of "ls -l".
			info := a.attrs()
			if a.bad {
				return c.malformed()
			}
			if seen++; seen > maxEntries {
				return errTooMany
			}
			if entry == "." || entry == ".." {
				continue
			}
			if err := visit(entry, info); err != nil {
				return err
			}
		}
	}
}

// WriteFile writes a new file of size bytes, gives it a modification time and flushes it when the server can
// (S19-STO-2). A name that exists is an error. After a failure the file may be there, in part.
func (c *Client) WriteFile(ctx context.Context, name string, body io.Reader, size int64, modified time.Time) error {
	handle, err := c.openHandle(ctx, packetOpen,
		path(name).u32(openWrite|openCreate|openExcl).u32(attrPermission).u32(fileMode).data)
	if err != nil {
		return err
	}
	err = c.writeBody(ctx, handle, body, size)
	if err == nil {
		err = c.finishFile(ctx, handle, size, modified)
	}
	return errors.Join(err, c.closeHandle(ctx, handle))
}

func (c *Client) writeBody(ctx context.Context, handle string, body io.Reader, size int64) error {
	var sent []*request
	oldest := func() error {
		r := sent[0]
		sent = sent[1:]
		return c.done(ctx, r)
	}
	chunk := make([]byte, chunkBytes)
	for offset := int64(0); offset < size; {
		n := min(size-offset, chunkBytes)
		if _, err := io.ReadFull(body, chunk[:n]); err != nil {
			return err
		}
		if len(sent) == window {
			if err := oldest(); err != nil {
				return err
			}
		}
		r, err := c.start(ctx, packetWrite, path(handle).u64(uint64(offset)).bytes(chunk[:n]).data) // #nosec G115 -- An offset is not negative.
		if err != nil {
			return err
		}
		sent = append(sent, r)
		offset += n
	}
	for len(sent) > 0 {
		if err := oldest(); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) finishFile(ctx context.Context, handle string, size int64, modified time.Time) error {
	stamp := modified.Unix()
	if stamp < 0 || stamp > math.MaxUint32 {
		return errors.New("sftp: modification time out of range")
	}
	at := uint32(stamp)
	if err := c.do(ctx, packetFsetstat, path(handle).u32(attrTimes).u32(at).u32(at).data); err != nil {
		return err
	}
	if c.fsync {
		if err := c.do(ctx, packetExtended, path(extensionFsync).text(handle).data); err != nil {
			return err
		}
	}
	info, err := c.info(ctx, packetFstat, handle)
	if err != nil {
		return err
	}
	if info.Size != size {
		return errors.New("sftp: the server kept another size than was written")
	}
	return nil
}

// Space is a server's disk as statvfs tells it.
type Space struct{ Free, Total int64 }

// Space reads the free space at name, or ErrNoSpaceInfo.
func (c *Client) Space(ctx context.Context, name string) (Space, error) {
	if !c.statvfs {
		return Space{}, ErrNoSpaceInfo
	}
	a, err := c.call(ctx, packetExtended, path(extensionStatVFS).text(name).data)
	if err != nil {
		return Space{}, err
	}
	if a, err = c.expect(a, packetExtendedReply); err != nil {
		return Space{}, err
	}
	a.u64()
	block, blocks := a.u64(), a.u64()
	a.u64()
	available := a.u64()
	if a.bad {
		return Space{}, c.malformed()
	}
	if block == 0 || blocks == 0 || blocks > math.MaxInt64/block || available > blocks {
		return Space{}, ErrNoSpaceInfo
	}
	return Space{Free: int64(available * block), Total: int64(blocks * block)}, nil // #nosec G115 -- Bounded above.
}
