package backups

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/s3"
)

// moveClockSlack covers the difference between the hub's clock and the bucket's when telling copied objects apart.
const moveClockSlack = time.Hour

// bucketView is a bucket repository as of a time (S14-STO-6).
type bucketView struct {
	b    *bucketObjects
	asOf time.Time
}

func (b *bucketObjects) view(_ context.Context, asOf time.Time) (repoView, error) {
	return &bucketView{b: b, asOf: asOf}, nil
}

// copied reports a version the move may have written: its receipt time is in its metadata.
func (b *bucketObjects) copied(modified time.Time) bool {
	if b.moveFrom == 0 {
		return false
	}
	to := b.now()
	if b.moveTo != 0 {
		to = time.UnixMilli(b.moveTo)
	}
	return !modified.Before(time.UnixMilli(b.moveFrom).Add(-moveClockSlack)) && !modified.After(to.Add(moveClockSlack))
}

// each visits the version every key under prefix shows as of the view's time. It holds no versions, so a key with many
// of them hides nothing.
func (v *bucketView) each(ctx context.Context, prefix string, visit func(path string, entry s3.Version) error) error {
	key, done := "", false
	return bucketFailure("list", v.b.client.ListVersions(ctx, v.b.prefix+prefix, func(entry s3.Version) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Key != key {
			key, done = entry.Key, false
		}
		if done {
			return nil
		}
		at := entry.LastModified
		if !entry.DeleteMarker && at.After(v.asOf) && v.b.copied(at) {
			object, err := v.b.client.Head(ctx, entry.Key, entry.VersionID)
			if err != nil && !errors.Is(err, s3.ErrNotFound) {
				return bucketFailure("head", err)
			}
			at = receivedAt(object)
		}
		if at.After(v.asOf) {
			return nil
		}
		done = true
		if entry.DeleteMarker {
			return nil
		}
		return visit(strings.TrimPrefix(entry.Key, v.b.prefix), entry)
	}))
}

func (v *bucketView) open(ctx context.Context, ref objectRef, end func(int64) int64) (io.ReadSeekCloser, objectInfo, error) {
	if ref.kind == "locks" {
		return nil, objectInfo{}, os.ErrNotExist
	}
	key := v.b.key(ref)
	if !v.b.versioned {
		reader, info, err := v.b.openVersion(ctx, key, "", end)
		if err == nil && info.received.After(v.asOf) {
			return nil, objectInfo{}, errors.Join(os.ErrNotExist, reader.Close())
		}
		return reader, info, err
	}
	var version string
	found := false
	err := v.each(ctx, ref.path(), func(path string, entry s3.Version) error {
		if path == ref.path() {
			version, found = entry.VersionID, true
		}
		return nil
	})
	if err != nil {
		return nil, objectInfo{}, err
	}
	if !found {
		return nil, objectInfo{}, os.ErrNotExist
	}
	return v.b.openVersion(ctx, key, version, end)
}

func (v *bucketView) list(ctx context.Context, kind string, _ bool, visit func(string, int64) error) error {
	if kind == "locks" {
		return nil
	}
	if !v.b.versioned {
		err := v.b.client.List(ctx, v.b.prefix+kind+"/", func(item s3.Listed) error {
			ref, ok := refOf(strings.TrimPrefix(item.Key, v.b.prefix))
			if !ok || ref.kind != kind || item.LastModified.After(v.asOf) {
				return nil
			}
			return visit(ref.name, item.Size)
		})
		return bucketFailure("list", err)
	}
	return v.each(ctx, kind+"/", func(path string, entry s3.Version) error {
		ref, ok := refOf(path)
		if !ok || ref.kind != kind {
			return nil
		}
		return visit(ref.name, entry.Size)
	})
}

// layeredObjects is a hub-bucket repository that lived on the disk: while it moves its disk files are read too,
// afterwards only its disk trash until it expires (S14-MOV-2, S14-MOV-5).
type layeredObjects struct {
	*bucketObjects
	disk   diskObjects
	moving bool
}

func (l layeredObjects) stat(ctx context.Context, ref objectRef) (objectInfo, error) {
	info, err := l.bucketObjects.stat(ctx, ref)
	if l.moving && notExist(err) {
		return l.disk.stat(ctx, ref)
	}
	return info, err
}

func (l layeredObjects) open(ctx context.Context, ref objectRef, end func(int64) int64) (io.ReadSeekCloser, objectInfo, error) {
	reader, info, err := l.bucketObjects.open(ctx, ref, end)
	if l.moving && notExist(err) {
		return l.disk.open(ctx, ref, end)
	}
	return reader, info, err
}

func (l layeredObjects) list(ctx context.Context, kind string, sized bool, visit func(string, int64) error) error {
	if !l.moving {
		return l.bucketObjects.list(ctx, kind, sized, visit)
	}
	return listBoth(ctx, kind, sized, visit, l.bucketObjects.list, l.disk.list)
}

func listBoth(ctx context.Context, kind string, sized bool, visit func(string, int64) error,
	first, second func(context.Context, string, bool, func(string, int64) error) error,
) error {
	var seen nameSet
	if err := first(ctx, kind, sized, func(name string, size int64) error {
		if err := seen.add(nameKey(name)); err != nil {
			return err
		}
		return visit(name, size)
	}); err != nil {
		return err
	}
	return second(ctx, kind, sized, func(name string, size int64) error {
		if seen.has(nameKey(name)) {
			return nil
		}
		return visit(name, size)
	})
}

func (l layeredObjects) removeLock(ctx context.Context, ref objectRef) (freed, trashed int64, err error) {
	freed, trashed, err = l.bucketObjects.removeLock(ctx, ref)
	if !l.moving || err != nil && !notExist(err) {
		return freed, trashed, err
	}
	diskFreed, _, diskErr := l.disk.removeLock(ctx, ref)
	if notExist(err) {
		return diskFreed, 0, diskErr
	}
	if diskErr != nil && !notExist(diskErr) {
		return freed, trashed, diskErr
	}
	return freed, trashed, nil
}

func (l layeredObjects) trash(ctx context.Context, ref objectRef, info objectInfo, now time.Time) (int64, error) {
	if l.moving {
		if local, err := l.disk.stat(ctx, ref); err == nil {
			if _, err := l.disk.trash(ctx, ref, local, now); err != nil {
				return 0, err
			}
		}
		if _, err := l.bucketObjects.stat(ctx, ref); notExist(err) {
			return info.charge(), nil
		}
	}
	return l.bucketObjects.trash(ctx, ref, info, now)
}

func (l layeredObjects) measure(ctx context.Context, landing map[string]bool) (int64, int64, error) {
	used, trash, err := l.bucketObjects.measure(ctx, landing)
	if err != nil {
		return 0, 0, err
	}
	_, diskTrash, err := l.disk.measure(ctx, nil)
	if err != nil || !l.moving {
		return used, trash + diskTrash, err
	}
	current, err := l.currentFiles(ctx)
	if err != nil {
		return 0, 0, err
	}
	err = l.disk.liveFiles(ctx, func(ref objectRef, size int64) error {
		if !current.has(fileKey(ref, size)) {
			used += hubCharge(size)
		}
		return nil
	})
	return used, trash + diskTrash, err
}

func (l layeredObjects) view(ctx context.Context, asOf time.Time) (repoView, error) {
	bucket, _ := l.bucketObjects.view(ctx, asOf)
	disk, err := l.disk.view(ctx, asOf)
	if err != nil {
		return nil, err
	}
	return layeredView{bucket: bucket, disk: disk}, nil
}

type layeredView struct{ bucket, disk repoView }

func (v layeredView) open(ctx context.Context, ref objectRef, end func(int64) int64) (io.ReadSeekCloser, objectInfo, error) {
	reader, info, err := v.bucket.open(ctx, ref, end)
	if notExist(err) {
		return v.disk.open(ctx, ref, end)
	}
	return reader, info, err
}

func (v layeredView) list(ctx context.Context, kind string, sized bool, visit func(string, int64) error) error {
	return listBoth(ctx, kind, sized, visit, v.bucket.list, v.disk.list)
}

func (l layeredObjects) pruneTrash(ctx context.Context, now time.Time, days int) (int64, bool, error) {
	trash, changed, err := l.bucketObjects.pruneTrash(ctx, now, days)
	if err != nil {
		return 0, false, err
	}
	_, diskChanged, err := l.disk.pruneTrash(ctx, now, days)
	if err != nil || !changed && !diskChanged {
		return 0, false, err
	}
	if !changed {
		if _, trash, err = l.bucketObjects.measure(ctx, nil); err != nil {
			return 0, false, err
		}
	}
	_, diskTrash, err := l.disk.measure(ctx, nil)
	return trash + diskTrash, err == nil, err
}

func (l layeredObjects) trashDays(ctx context.Context) ([]TrashDay, error) {
	bucket, err := l.bucketObjects.trashDays(ctx)
	if err != nil {
		return nil, err
	}
	disk, err := l.disk.trashDays(ctx)
	return mergeTrashDays(bucket, disk), err
}

// restoreTrash restores the bucket's trash, then the disk's: into the disk while the move runs, else into the
// bucket (S14-MOV-5).
func (l layeredObjects) restoreTrash(ctx context.Context, since string) (TrashRestore, error) {
	result, err := l.bucketObjects.restoreTrash(ctx, since)
	if err != nil {
		return result, err
	}
	if l.moving {
		disk, err := l.disk.restoreTrash(ctx, since)
		result.Moved += disk.Moved
		result.Skipped += disk.Skipped
		return result, err
	}
	root, err := l.disk.root()
	if err != nil {
		return result, err
	}
	defer root.Close()
	err = l.disk.walkTrash(ctx, since, func(_ string, ref objectRef, path string, _ int64) error {
		if _, err := l.bucketObjects.stat(ctx, ref); err == nil {
			result.Skipped++
			return nil
		} else if !notExist(err) {
			return err
		}
		if err := l.putLocal(ctx, root, ref, path); err != nil {
			return err
		}
		result.Moved++
		return root.Remove(path)
	})
	return result, err
}

// putLocal copies a disk file into the bucket with its modification time as the receipt time.
func (b *bucketObjects) putLocal(ctx context.Context, root *os.Root, ref objectRef, path string) error {
	f, err := root.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	digest, md5 := sha256.New(), s3.NewMD5()
	if _, err := io.CopyBuffer(io.MultiWriter(digest, md5), f, make([]byte, copyBufferBytes)); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return b.putReader(ctx, ref, f, info.Size(), digest.Sum(nil), md5.Sum(nil), info.ModTime())
}

func (l layeredObjects) purge(ctx context.Context) error {
	if err := l.bucketObjects.purge(ctx); err != nil {
		return err
	}
	return l.disk.purge(ctx)
}
