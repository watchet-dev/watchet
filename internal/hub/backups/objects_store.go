package backups

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
)

// objectRef names one repository file: kind is "" for config, else data, keys, locks, snapshots or index.
type objectRef struct{ kind, name string }

// path is the file's place inside a repository, with "/" separators.
func (r objectRef) path() string {
	switch r.kind {
	case "":
		return "config"
	case "data":
		return "data/" + r.name[:2] + "/" + r.name
	default:
		return r.kind + "/" + r.name
	}
}

// refOf parses a repository-relative path back into a ref; ok is false for anything restic does not write.
func refOf(path string) (objectRef, bool) {
	if path == "config" {
		return objectRef{name: "config"}, true
	}
	kind, rest, found := strings.Cut(path, "/")
	if !found {
		return objectRef{}, false
	}
	switch kind {
	case "data":
		dir, name, found := strings.Cut(rest, "/")
		if !found || !hexName(name, 64) || dir != name[:2] {
			return objectRef{}, false
		}
		return objectRef{kind, name}, true
	case "keys", "locks", "snapshots", "index":
		if !hexName(rest, 64) {
			return objectRef{}, false
		}
		return objectRef{kind, rest}, true
	}
	return objectRef{}, false
}

// objectInfo is a stored file's size and receipt time (S5-RST-5: the hub's time when it landed).
type objectInfo struct {
	size     int64
	received time.Time
	written  time.Time // when the bucket got the object; zero on other storage
	inHub    bool      // in hub storage, whose budget it takes
}

// charge is what the object counts in the byte counters.
func (i objectInfo) charge() int64 {
	if i.inHub {
		return hubCharge(i.size)
	}
	return i.size
}

// hubBlock is the least a file takes on the hub disk.
const hubBlock = 4 << 10

// hubCharge is what an object of size bytes counts in hub storage: a tiny one still takes a block and an inode on the
// disk, and in the hub bucket its place in every listing (S5-BUD-6).
func hubCharge(size int64) int64 { return max(size, hubBlock) }

// spoolFile is an upload's local copy before it is stored, with its digests.
type spoolFile struct {
	file          *os.File
	path, stored  string
	root          *os.Root
	size          int64
	sha256, md5   []byte
	durable, done bool
}

var (
	errNoRepository = errors.New("repository not created")
	errNotRegular   = errors.New("repository entry is not a regular file")
)

// repoObjects is where one repository's files live: the hub disk, a bucket, or both while a repository moves
// (S14-STO-*, S14-MOV-2). The caller holds the repository lock where Stage 5 requires it.
type repoObjects interface {
	create(ctx context.Context) error
	stat(ctx context.Context, ref objectRef) (objectInfo, error)
	open(ctx context.Context, ref objectRef, end func(size int64) int64) (io.ReadSeekCloser, objectInfo, error)
	list(ctx context.Context, kind string, sized bool, visit func(name string, size int64) error) error
	spool(ctx context.Context) (*spoolFile, error)
	// put stores a spooled upload; a name that exists by then returns os.ErrExist and changes nothing.
	put(ctx context.Context, ref objectRef, file *spoolFile, received time.Time) error
	release(file *spoolFile) error
	// atomic reports whether put is a quick local link that runs under the repository lock.
	atomic() bool
	// removeLock deletes a lock. trashed is what of it the bucket's default retention keeps in the trash.
	removeLock(ctx context.Context, ref objectRef) (freed, trashed int64, err error)
	// trash moves a deleted file into the trash and returns how much the trash grew. Like removeLock and measure it
	// counts charged bytes (objectInfo.charge), which the counters hold.
	trash(ctx context.Context, ref objectRef, info objectInfo, now time.Time) (int64, error)
	// measure returns used and trash bytes; landing paths are uploads in flight, counted when they finish.
	measure(ctx context.Context, landing map[string]bool) (used, trash int64, err error)
	view(ctx context.Context, asOf time.Time) (repoView, error)
	// pruneTrash deletes trash older than days and returns the trash bytes left when anything changed.
	pruneTrash(ctx context.Context, now time.Time, days int) (trash int64, changed bool, err error)
	trashDays(ctx context.Context) ([]TrashDay, error)
	restoreTrash(ctx context.Context, since string) (TrashRestore, error)
	purge(ctx context.Context) error
}

// repoView is a repository as it was at a point in time (S5-TOK-5, S14-STO-6).
type repoView interface {
	open(ctx context.Context, ref objectRef, end func(size int64) int64) (io.ReadSeekCloser, objectInfo, error)
	list(ctx context.Context, kind string, sized bool, visit func(name string, size int64) error) error
}

func notExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// trashDayOf is the UTC day a file entered the trash.
func trashDayOf(t time.Time) string { return t.UTC().Format(trashDayFormat) }

// hasHistoricalTrash reports the kinds a point-in-time view and trash restore read from the trash.
func hasHistoricalTrash(kind string) bool {
	return kind == "data" || kind == "index" || kind == "snapshots"
}

func mergeTrashDays(lists ...[]TrashDay) []TrashDay {
	days := map[string]TrashDay{}
	for _, list := range lists {
		for _, day := range list {
			merged := days[day.Day]
			merged.Day = day.Day
			merged.Files += day.Files
			merged.Bytes += day.Bytes
			days[day.Day] = merged
		}
	}
	out := make([]TrashDay, 0, len(days))
	for _, day := range days {
		out = append(out, day)
	}
	slices.SortFunc(out, func(a, b TrashDay) int { return strings.Compare(a.Day, b.Day) })
	return out
}

// fullEnd reads an object to its end.
func fullEnd(size int64) int64 { return size }
