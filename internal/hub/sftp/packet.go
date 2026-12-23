package sftp

import (
	"encoding/binary"
	"math"
	"time"
)

// The packets of SFTP version 3 the client uses.
const (
	packetInit          = 1
	packetVersion       = 2
	packetOpen          = 3
	packetClose         = 4
	packetRead          = 5
	packetWrite         = 6
	packetLstat         = 7
	packetFstat         = 8
	packetFsetstat      = 10
	packetOpendir       = 11
	packetReaddir       = 12
	packetRemove        = 13
	packetMkdir         = 14
	packetRmdir         = 15
	packetRename        = 18
	packetStatus        = 101
	packetHandle        = 102
	packetData          = 103
	packetName          = 104
	packetAttrs         = 105
	packetExtended      = 200
	packetExtendedReply = 201
)

const (
	openRead   = 0x01
	openWrite  = 0x02
	openCreate = 0x08
	openExcl   = 0x20

	attrSize       = 0x01
	attrOwner      = 0x02
	attrPermission = 0x04
	attrTimes      = 0x08
	attrExtended   = 0x80000000

	modeType      = 0o170000
	modeDirectory = 0o040000
	modeRegular   = 0o100000

	maxPacket = 256 << 10
	// maxHandle is the longest handle the protocol allows.
	maxHandle = 256
)

// Info is what a server tells of a file.
type Info struct {
	Size     int64
	Modified time.Time
	mode     uint32
}

// Regular reports a regular file, or one whose type the server does not tell.
func (i Info) Regular() bool { return i.mode&modeType == modeRegular || i.mode&modeType == 0 }

// Dir reports a folder, or an entry whose type the server does not tell.
func (i Info) Dir() bool { return i.mode&modeType == modeDirectory || i.mode&modeType == 0 }

type encoder struct{ data []byte }

func (e *encoder) u32(v uint32) *encoder {
	e.data = binary.BigEndian.AppendUint32(e.data, v)
	return e
}

func (e *encoder) u64(v uint64) *encoder {
	e.data = binary.BigEndian.AppendUint64(e.data, v)
	return e
}

func (e *encoder) text(s string) *encoder {
	e.u32(uint32(len(s))) // #nosec G115 -- Paths and handles are far below 4 GiB.
	e.data = append(e.data, s...)
	return e
}

func (e *encoder) bytes(b []byte) *encoder {
	e.u32(uint32(len(b))) // #nosec G115 -- Chunks are 32 KiB.
	e.data = append(e.data, b...)
	return e
}

// decoder reads an answer; bad is set once and stays, so a caller checks it at the end.
type decoder struct {
	data []byte
	bad  bool
}

func (d *decoder) take(n int) []byte {
	if d.bad || n < 0 || len(d.data) < n {
		d.bad = true
		return nil
	}
	out := d.data[:n]
	d.data = d.data[n:]
	return out
}

func (d *decoder) u32() uint32 {
	if b := d.take(4); b != nil {
		return binary.BigEndian.Uint32(b)
	}
	return 0
}

func (d *decoder) u64() uint64 {
	if b := d.take(8); b != nil {
		return binary.BigEndian.Uint64(b)
	}
	return 0
}

func (d *decoder) bytes() []byte {
	n := d.u32()
	if n > maxPacket {
		d.bad = true
	}
	return d.take(int(n))
}

func (d *decoder) attrs() Info {
	var info Info
	flags := d.u32()
	if flags&attrSize != 0 {
		size := d.u64()
		if size > math.MaxInt64 {
			d.bad = true
		}
		info.Size = int64(size) // #nosec G115 -- Checked above.
	}
	if flags&attrOwner != 0 {
		d.take(8)
	}
	if flags&attrPermission != 0 {
		info.mode = d.u32()
	}
	if flags&attrTimes != 0 {
		d.u32()
		info.Modified = time.Unix(int64(d.u32()), 0)
	}
	if flags&attrExtended != 0 {
		for n := d.u32(); n > 0 && !d.bad; n-- {
			d.bytes()
			d.bytes()
		}
	}
	return info
}
