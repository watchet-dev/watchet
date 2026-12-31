package backups

import (
	"errors"
	"slices"
	"strconv"
)

// maxListedNames bounds the files of a repository whose names the hub holds at once. In packs of 16 MB they make a
// repository of 8 TB.
const maxListedNames = 500_000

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

// nameKey tells names of one kind apart by their first eight bytes: names are hashes. It takes a checked name, 64 hex
// digits.
func nameKey(name string) uint64 {
	key, _ := strconv.ParseUint(name[:16], 16, 64)
	return key
}

// fileKey tells the files of a repository apart by kind, name and size: a file there with another size is another file.
func fileKey(ref objectRef, size int64) uint64 {
	var name uint64
	if ref.kind != "" { // The config is the only file without a hash for a name.
		name = nameKey(ref.name)
	}
	return (name^uint64(size))<<3 | uint64(slices.Index(objectDirectories, ref.kind)+1)
}
