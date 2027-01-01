package backups

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/s3"
)

const (
	receivedMeta = "watchet-received"
	// maxKeyVersions is what keyVersions holds of one key. A repository writes a file once under its hash; only a key
	// deleted and uploaded again gets a few more versions. A server that repeats this on purpose has the trash of that
	// one key cleaned in parts; the rest of its repository must stay restorable and cleanable.
	maxKeyVersions = 10_000
)

// bucketObjects is a repository under <target prefix><location>/ in a bucket (S14-STO-1).
type bucketObjects struct {
	client    *s3.Client
	prefix    string
	spoolDir  string
	versioned bool
	// hub is the hub bucket: the hub prunes its trash and purges its versions (S14-STO-5).
	hub  bool
	lock func(now time.Time) *s3.Lock
	now  func() time.Time
	// moveFrom and moveTo bound the move that copied disk files in (S14-STO-6); zero when it never moved.
	moveFrom, moveTo int64
}

func (b *bucketObjects) key(ref objectRef) string { return b.prefix + ref.path() }

// pinned is the version id a read or delete of object names: none without versioning, where a store may still
// name one it does not take back (Cloudflare R2).
func (b *bucketObjects) pinned(object s3.Object) string {
	if !b.versioned {
		return ""
	}
	return object.VersionID
}

func (*bucketObjects) create(context.Context) error { return nil }

func receivedAt(object s3.Object) time.Time {
	if ms, err := strconv.ParseInt(object.Metadata[receivedMeta], 10, 64); err == nil && ms > 0 {
		return time.UnixMilli(ms)
	}
	return object.LastModified
}

// charge is what an object of the repository counts (S5-BUD-6): a workspace's own bucket is outside of any budget.
func (b *bucketObjects) charge(size int64) int64 {
	if b.hub {
		return hubCharge(size)
	}
	return size
}

func (b *bucketObjects) stat(ctx context.Context, ref objectRef) (objectInfo, error) {
	object, err := b.client.Head(ctx, b.key(ref), "")
	if errors.Is(err, s3.ErrNotFound) {
		return objectInfo{}, os.ErrNotExist
	}
	if err != nil {
		return objectInfo{}, bucketFailure("head", err)
	}
	return objectInfo{size: object.Size, received: receivedAt(object), written: object.LastModified, inHub: b.hub}, nil
}

func (b *bucketObjects) open(ctx context.Context, ref objectRef, end func(int64) int64) (io.ReadSeekCloser, objectInfo, error) {
	return b.openVersion(ctx, b.key(ref), "", end)
}

func (b *bucketObjects) openVersion(ctx context.Context, key, version string, end func(int64) int64) (io.ReadSeekCloser, objectInfo, error) {
	object, err := b.client.Head(ctx, key, version)
	if errors.Is(err, s3.ErrNotFound) {
		return nil, objectInfo{}, os.ErrNotExist
	}
	if err != nil {
		return nil, objectInfo{}, bucketFailure("head", err)
	}
	reader := &bucketReader{ctx: ctx, client: b.client, key: key, version: b.pinned(object), size: object.Size}
	reader.end = min(object.Size, max(0, end(object.Size)))
	return reader, objectInfo{size: object.Size, received: receivedAt(object), inHub: b.hub}, nil
}

func (b *bucketObjects) list(ctx context.Context, kind string, _ bool, visit func(string, int64) error) error {
	dir := b.prefix + kind + "/"
	err := b.client.List(ctx, dir, func(item s3.Listed) error {
		ref, ok := refOf(strings.TrimPrefix(item.Key, b.prefix))
		if !ok || ref.kind != kind {
			return nil
		}
		return visit(ref.name, item.Size)
	})
	return bucketFailure("list", err)
}

func (b *bucketObjects) spool(context.Context) (*spoolFile, error) { return newSpool(b.spoolDir) }

// newSpool is a local copy of an upload to storage off the hub's disk.
func newSpool(dir string) (*spoolFile, error) {
	f, err := os.CreateTemp(dir, "upload-")
	if err != nil {
		return nil, err
	}
	return &spoolFile{file: f, path: f.Name()}, nil
}

func (b *bucketObjects) put(ctx context.Context, ref objectRef, file *spoolFile, at time.Time) error {
	if _, err := file.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return b.putReader(ctx, ref, file.file, file.size, file.sha256, file.md5, at)
}

func (b *bucketObjects) putReader(ctx context.Context, ref objectRef, body io.Reader, size int64, sum, md5 []byte, at time.Time) error {
	opt := s3.PutOptions{SHA256: sum, MD5: md5, Metadata: map[string]string{receivedMeta: strconv.FormatInt(at.UnixMilli(), 10)}}
	if b.lock != nil && ref.kind != "locks" {
		opt.Lock = b.lock(b.now())
	}
	_, err := b.client.Put(ctx, b.key(ref), body, size, opt)
	return bucketFailure("put", err)
}

func (*bucketObjects) release(file *spoolFile) error { return releaseSpool(file) }

func releaseSpool(file *spoolFile) error {
	if file == nil || file.done {
		return nil
	}
	file.done = true
	_ = file.file.Close()
	return os.Remove(file.path)
}

func (*bucketObjects) atomic() bool { return false }

func (b *bucketObjects) removeLock(ctx context.Context, ref objectRef) (freed, trashed int64, err error) {
	object, err := b.client.Head(ctx, b.key(ref), "")
	if errors.Is(err, s3.ErrNotFound) {
		return 0, 0, os.ErrNotExist
	}
	if err != nil {
		return 0, 0, bucketFailure("head", err)
	}
	size := b.charge(object.Size)
	err = b.client.Delete(ctx, b.key(ref), b.pinned(object))
	if s3.Locked(err) && b.versioned {
		// The bucket's default retention locked it: hide it behind a delete marker, the trash keeps it until then.
		err, trashed = b.client.Delete(ctx, b.key(ref), ""), size
	}
	if err != nil && !errors.Is(err, s3.ErrNotFound) {
		return 0, 0, bucketFailure("delete", err)
	}
	return size, trashed, nil
}

func (b *bucketObjects) trash(ctx context.Context, ref objectRef, info objectInfo, _ time.Time) (int64, error) {
	if err := b.client.Delete(ctx, b.key(ref), ""); err != nil && !errors.Is(err, s3.ErrNotFound) {
		return 0, bucketFailure("delete", err)
	}
	if !b.versioned {
		return 0, nil
	}
	return info.charge(), nil
}

func (b *bucketObjects) measure(ctx context.Context, landing map[string]bool) (used, trash int64, err error) {
	if !b.versioned {
		err = b.client.List(ctx, b.prefix, func(item s3.Listed) error {
			if !landing[strings.TrimPrefix(item.Key, b.prefix)] {
				used += b.charge(item.Size)
			}
			return nil
		})
		return used, 0, bucketFailure("list", err)
	}
	err = b.client.ListVersions(ctx, b.prefix, func(v s3.Version) error {
		switch {
		case v.DeleteMarker:
		case !v.Latest:
			trash += b.charge(v.Size)
		case !landing[strings.TrimPrefix(v.Key, b.prefix)]:
			used += b.charge(v.Size)
		}
		return nil
	})
	return used, trash, bucketFailure("list", err)
}

// currentFiles holds the fileKey of every current file of the repository.
func (b *bucketObjects) currentFiles(ctx context.Context) (*nameSet, error) {
	files := &nameSet{}
	err := b.client.List(ctx, b.prefix, func(item s3.Listed) error {
		ref, ok := refOf(strings.TrimPrefix(item.Key, b.prefix))
		if !ok {
			return nil
		}
		return files.add(fileKey(ref, item.Size))
	})
	return files, bucketFailure("list", err)
}

// everHeld are the files the bucket holds or held: maintenance may have deleted some since.
func (b *bucketObjects) everHeld(ctx context.Context) (*nameSet, error) {
	files := &nameSet{}
	err := b.keyVersions(ctx, "", func(path string, entries []s3.Version, _ bool) error {
		ref, ok := refOf(path)
		if !ok {
			return nil
		}
		for _, entry := range entries {
			if entry.DeleteMarker {
				continue
			}
			if err := files.add(fileKey(ref, entry.Size)); err != nil {
				return err
			}
		}
		return nil
	})
	return files, err
}

// keyVersions visits every key of the repository with its versions and delete markers, newest first. cut says that the
// key has more of them, older than the maxKeyVersions given.
func (b *bucketObjects) keyVersions(ctx context.Context, prefix string, visit func(path string, entries []s3.Version, cut bool) error) error {
	var key string
	var entries []s3.Version
	cut := false
	flush := func() error {
		if len(entries) == 0 {
			return nil
		}
		return visit(strings.TrimPrefix(key, b.prefix), entries, cut)
	}
	err := b.client.ListVersions(ctx, b.prefix+prefix, func(v s3.Version) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if v.Key != key {
			if err := flush(); err != nil {
				return err
			}
			key, entries, cut = v.Key, entries[:0], false
		}
		if len(entries) == maxKeyVersions {
			cut = true
			return nil
		}
		entries = append(entries, v)
		return nil
	})
	if err == nil {
		err = flush()
	}
	return bucketFailure("list", err)
}

// lockRefused reports a delete of a version refused under the hub bucket's Object Lock. Without Object Lock a refusal
// is a failure (a key that may not delete versions), not a version to wait out (S14-LCK-4).
func (b *bucketObjects) lockRefused(err error) bool {
	return s3.Locked(err) && b.lock != nil && b.lock(b.now()) != nil
}

// trashDay is the day entries[i] stopped being current: the time of the next newer entry of its key.
func trashDay(entries []s3.Version, i int) string { return trashDayOf(entries[i-1].LastModified) }

func (b *bucketObjects) pruneTrash(ctx context.Context, now time.Time, days int) (int64, bool, error) {
	if !b.hub || !b.versioned {
		return 0, false, nil
	}
	var trash int64
	removed, locked := 0, 0
	partial := false
	err := b.keyVersions(ctx, "", func(path string, entries []s3.Version, cut bool) error {
		if cut {
			partial = true
			slog.WarnContext(ctx, "backup bucket key has too many versions, cleaning it in parts", "prefix", b.prefix, "path", path)
		}
		kept := make([]bool, len(entries))
		kept[0] = true
		for i := 1; i < len(entries); i++ {
			v := entries[i]
			kept[i] = true
			// The expired markers of a key read in parts go too, or they would fill the part the next run reads.
			if v.DeleteMarker && !cut || !expiredTrashDay(trashDay(entries, i), now, days) {
				continue
			}
			err := b.client.Delete(ctx, v.Key, v.VersionID)
			switch {
			case err == nil || errors.Is(err, s3.ErrNotFound):
				kept[i] = false
				removed++
			case b.lockRefused(err):
				locked++
			default:
				return bucketFailure("delete", err)
			}
		}
		older := cut
		for i := len(entries) - 1; i >= 0; i-- {
			v := entries[i]
			if !v.DeleteMarker {
				if kept[i] {
					older = true
					if i > 0 {
						trash += b.charge(v.Size)
					}
				}
				continue
			}
			if older {
				continue
			}
			if err := b.client.Delete(ctx, v.Key, v.VersionID); err != nil && !errors.Is(err, s3.ErrNotFound) {
				return bucketFailure("delete", err)
			}
			removed++
		}
		return nil
	})
	if removed != 0 || locked != 0 {
		slog.InfoContext(ctx, "pruned backup bucket trash", "prefix", b.prefix, "removed", removed, "locked", locked)
	}
	// Of a key read in part the sum is too small: the measured one stays until the next reconcile.
	return trash, err == nil && !partial, err
}

func (b *bucketObjects) trashDays(ctx context.Context) ([]TrashDay, error) {
	if !b.versioned {
		return nil, nil
	}
	var days []TrashDay
	err := b.keyVersions(ctx, "", func(_ string, entries []s3.Version, _ bool) error {
		for i := 1; i < len(entries); i++ {
			if !entries[i].DeleteMarker {
				days = append(days, TrashDay{Day: trashDay(entries, i), Files: 1, Bytes: entries[i].Size})
			}
		}
		return nil
	})
	return mergeTrashDays(days), err
}

func (b *bucketObjects) restoreTrash(ctx context.Context, since string) (TrashRestore, error) {
	var result TrashRestore
	if !b.versioned {
		return result, nil
	}
	for _, kind := range []string{"data", "index", "snapshots"} {
		err := b.keyVersions(ctx, kind+"/", func(_ string, entries []s3.Version, _ bool) error {
			markers := 0
			for markers < len(entries) && entries[markers].DeleteMarker {
				markers++
			}
			for i := markers + 1; i < len(entries); i++ {
				if !entries[i].DeleteMarker && trashDay(entries, i) >= since {
					result.Skipped++
				}
			}
			if markers == 0 || markers == len(entries) || trashDay(entries, markers) < since {
				return nil
			}
			for _, marker := range entries[:markers] {
				if err := b.client.Delete(ctx, marker.Key, marker.VersionID); err != nil && !errors.Is(err, s3.ErrNotFound) {
					return bucketFailure("delete", err)
				}
			}
			result.Moved++
			return nil
		})
		if err != nil {
			return result, err
		}
	}
	return result, nil
}

func (b *bucketObjects) purge(ctx context.Context) error {
	if !b.hub {
		return nil
	}
	locked := 0
	err := b.client.ListVersions(ctx, b.prefix, func(v s3.Version) error {
		err := b.client.Delete(ctx, v.Key, v.VersionID)
		switch {
		case err == nil || errors.Is(err, s3.ErrNotFound):
		case b.lockRefused(err):
			locked++
		default:
			return err
		}
		return nil
	})
	if err != nil {
		return bucketFailure("purge", err)
	}
	if locked != 0 {
		return fmt.Errorf("%d objects are still under Object Lock; run purge again once it expires", locked)
	}
	return nil
}

// hashObject reads an object and returns its SHA-256 and size (S14-MOV-4).
func (b *bucketObjects) hashObject(ctx context.Context, ref objectRef) ([]byte, int64, error) {
	body, _, err := b.client.Get(ctx, b.key(ref), "", 0, -1)
	if errors.Is(err, s3.ErrNotFound) {
		return nil, 0, os.ErrNotExist
	}
	if err != nil {
		return nil, 0, bucketFailure("get", err)
	}
	defer body.Close()
	digest := sha256.New()
	n, err := io.CopyBuffer(digest, body, make([]byte, copyBufferBytes))
	if err != nil {
		return nil, 0, bucketFailure("get", err)
	}
	return digest.Sum(nil), n, nil
}

// bucketReader reads an object lazily with ranged GETs, so http.ServeContent can seek it (S14-STO-3).
type bucketReader struct {
	ctx                    context.Context
	client                 *s3.Client
	key, version           string
	size, offset, end      int64
	body                   io.ReadCloser
	requestedTo, bodyStart int64
}

func (r *bucketReader) Read(p []byte) (int, error) {
	if r.offset >= r.size {
		return 0, io.EOF
	}
	if r.body == nil {
		to := r.size
		if r.offset < r.end {
			to = r.end
		}
		body, _, err := r.client.Get(r.ctx, r.key, r.version, r.offset, to-r.offset)
		if err != nil {
			return 0, bucketFailure("get", err)
		}
		r.body, r.bodyStart, r.requestedTo = body, r.offset, to
	}
	n, err := r.body.Read(p)
	r.offset += int64(n)
	if errors.Is(err, io.EOF) {
		_ = r.body.Close()
		r.body = nil
		if r.offset < r.requestedTo {
			return n, io.ErrUnexpectedEOF
		}
		err = nil
		if r.offset >= r.size {
			err = io.EOF
		}
	}
	return n, err
}

func (r *bucketReader) Seek(offset int64, whence int) (int64, error) {
	next := offset
	switch whence {
	case io.SeekCurrent:
		next += r.offset
	case io.SeekEnd:
		next += r.size
	}
	if next < 0 {
		return 0, errors.New("negative position")
	}
	if next != r.offset && r.body != nil {
		_ = r.body.Close()
		r.body = nil
	}
	r.offset = next
	return next, nil
}

func (r *bucketReader) Close() error {
	if r.body == nil {
		return nil
	}
	return r.body.Close()
}

// errBucket marks a failed bucket request; restic gets 503 and retries (S14-STO-8).
type errBucket struct {
	op  string
	err error
}

func (e *errBucket) Error() string { return "backup bucket " + e.op + ": " + e.err.Error() }
func (e *errBucket) Unwrap() error { return e.err }

func bucketFailure(op string, err error) error {
	var known *errBucket
	if err == nil || errors.As(err, &known) || errors.Is(err, context.Canceled) {
		return err
	}
	return &errBucket{op: op, err: err}
}
