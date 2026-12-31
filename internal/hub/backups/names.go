package backups

import (
	"errors"
	"hash/maphash"
	"slices"
)

// maxListedNames bounds what a nameSet holds, in 32 MB.
const maxListedNames = 4_000_000

// maxMovedFiles bounds a repository that starts to move: the hub remembers every file it has read back. In packs of
// 16 MB that is 8 TB.
var maxMovedFiles = 500_000

var errTooManyFiles = errors.New("the repository has too many files")

// nameSet tells files apart by eight bytes each: a server can upload very many tiny files, and whole names, a hundred
// bytes each, would not fit in the hub's memory. Fill it before the first question: each one after an add sorts again.
type nameSet struct {
	keys   []uint64
	sorted bool
}

func (n *nameSet) add(key uint64) error {
	if len(n.keys) == maxListedNames {
		return errTooManyFiles
	}
	n.keys, n.sorted = append(n.keys, key), false
	return nil
}

func (n *nameSet) has(key uint64) bool {
	if !n.sorted {
		slices.Sort(n.keys)
		n.sorted = true
	}
	_, found := slices.BinarySearch(n.keys, key)
	return found
}

// keySeed makes the keys of this process: a server that could compute them could hide a file behind another one.
var keySeed = maphash.MakeSeed()

// nameKey tells names of one kind apart.
func nameKey(name string) uint64 { return maphash.String(keySeed, name) }

// fileKey tells the files of a repository apart by kind, name and size: a file there with another size is another file.
func fileKey(ref objectRef, size int64) uint64 {
	return maphash.Comparable(keySeed, struct {
		objectRef
		size int64
	}{ref, size})
}
