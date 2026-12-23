package backups

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/sftp"
)

// maxTrashNames bounds the names of the trash held in memory: those of one kind for a view, of a day for a cleanup.
const maxTrashNames = 200_000

// maxTrashDays is above the days any setting keeps.
const maxTrashDays = 1000

var errTrashTooLarge = errors.New("too many files in the trash")

// trashFolders lists the days the trash holds, from since on, oldest first.
func (o *sftpObjects) trashFolders(ctx context.Context, c *sftp.Client, since string) ([]string, error) {
	var days []string
	err := readFolder(ctx, c, o.trashed("", "", ""), func(name string, info sftp.Info) error {
		if validTrashDay(name) && name >= since && info.Dir() {
			days = append(days, name)
		}
		return nil
	})
	slices.Sort(days)
	days = slices.Compact(days)
	if err == nil && len(days) > maxTrashDays {
		return nil, errTrashTooLarge
	}
	return days, o.result("list", err)
}

// walkTrash visits the files of the trash from since on, one at a time.
func (o *sftpObjects) walkTrash(ctx context.Context, since string, visit func(day string, ref objectRef, info objectInfo) error) error {
	c, err := o.connect(ctx)
	if err != nil {
		return o.result("list", err)
	}
	days, err := o.trashFolders(ctx, c, since)
	if err != nil {
		return err
	}
	return o.visitTrash(ctx, c, days, objectDirectories, visit)
}

func (o *sftpObjects) visitTrash(ctx context.Context, c *sftp.Client, days, kinds []string, visit func(day string, ref objectRef, info objectInfo) error) error {
	var folders []string
	for _, day := range days {
		for _, kind := range kinds {
			folders = append(folders, path.Join(day, kind))
		}
	}
	return o.visitFolders(ctx, c, folders, func(folder string) string { return o.trashed(folder, "", "") },
		func(folder, name string, info objectInfo) error {
			if !hexName(name, 64) {
				return nil
			}
			return visit(path.Dir(folder), objectRef{path.Base(folder), name}, info)
		})
}

// pruneTrash removes the days whose time is over and uploads interrupted long ago (S19-STO-5, S19-STO-2).
func (o *sftpObjects) pruneTrash(ctx context.Context, now time.Time, days int) (int64, bool, error) {
	c, err := o.connect(ctx)
	if err != nil {
		return 0, false, o.result("delete", err)
	}
	if err := o.removeOldUploads(ctx, c, now); err != nil {
		return 0, false, err
	}
	kept, err := o.trashFolders(ctx, c, "")
	if err != nil {
		return 0, false, err
	}
	for len(kept) > 0 && expiredTrashDay(kept[0], now, days) {
		if err := o.removeTrashDay(ctx, c, kept[0]); err != nil {
			return 0, false, err
		}
		kept = kept[1:]
	}
	var trash int64
	err = o.visitTrash(ctx, c, kept, objectDirectories, func(_ string, _ objectRef, info objectInfo) error {
		trash += info.size
		return nil
	})
	return trash, err == nil, err
}

func (o *sftpObjects) removeTrashDay(ctx context.Context, c *sftp.Client, day string) error {
	var names []string
	if err := o.visitTrash(ctx, c, []string{day}, objectDirectories, func(_ string, ref objectRef, _ objectInfo) error {
		if len(names) == maxTrashNames {
			return errTrashTooLarge
		}
		names = append(names, o.trashed(day, ref.kind, ref.name))
		return nil
	}); err != nil && !errors.Is(err, errTrashTooLarge) {
		return err
	}
	if err := o.removeAll(ctx, c, names); err != nil || len(names) == maxTrashNames {
		return err // A day over the bound goes on at the next run.
	}
	folders := []string{""}
	folders = append(folders, objectDirectories...)
	slices.Reverse(folders)
	for _, kind := range folders {
		// A folder that keeps files of others, such as the indexes of a NAS, stays; the next run finds nothing in it.
		var refused *sftp.StatusError
		if err := c.Rmdir(ctx, o.trashed(day, kind, "")); err != nil && !notExist(err) && !errors.As(err, &refused) {
			return o.result("delete", err)
		}
	}
	return nil
}

func (o *sftpObjects) removeAll(ctx context.Context, c *sftp.Client, names []string) error {
	return o.result("delete", inParallel(ctx, names, func(ctx context.Context, name string) error {
		if err := c.Remove(ctx, name); err != nil && !notExist(err) {
			return err
		}
		return nil
	}))
}

func (o *sftpObjects) removeOldUploads(ctx context.Context, c *sftp.Client, now time.Time) error {
	var old []string
	err := readFolder(ctx, c, o.live(".tmp"), func(name string, info sftp.Info) error {
		if info.Regular() && now.Sub(info.Modified) > tmpLifetime && len(old) < maxTrashNames {
			old = append(old, o.live(".tmp/"+path.Base(name)))
		}
		return nil
	})
	if err != nil {
		return o.result("list", err)
	}
	return o.removeAll(ctx, c, old)
}

func (o *sftpObjects) trashDays(ctx context.Context) ([]TrashDay, error) {
	days := map[string]TrashDay{}
	err := o.walkTrash(ctx, "", func(day string, _ objectRef, info objectInfo) error {
		sum := days[day]
		days[day] = TrashDay{Day: day, Files: sum.Files + 1, Bytes: sum.Bytes + info.size}
		return nil
	})
	var list []TrashDay
	for _, day := range days {
		list = append(list, day)
	}
	return mergeTrashDays(list), err
}

func (o *sftpObjects) restoreTrash(ctx context.Context, since string) (TrashRestore, error) {
	var result TrashRestore
	c, err := o.connect(ctx)
	if err != nil {
		return result, o.result("restore", err)
	}
	err = o.walkTrash(ctx, since, func(day string, ref objectRef, _ objectInfo) error {
		to := o.live(ref.path())
		if _, err := c.Stat(ctx, to); err == nil {
			result.Skipped++
			return nil
		} else if !notExist(err) {
			return o.result("restore", err)
		}
		from := o.trashed(day, ref.kind, ref.name)
		if err := inFolder(ctx, c, to, func() error { return c.Rename(ctx, from, to) }); err != nil {
			return o.result("restore", err)
		}
		result.Moved++
		return nil
	})
	return result, err
}

// sftpView is a repository as of a time: live files received by then, else those deleted since (S19-STO-6).
type sftpView struct {
	o    *sftpObjects
	asOf time.Time
}

func (o *sftpObjects) view(_ context.Context, asOf time.Time) (repoView, error) {
	return &sftpView{o: o, asOf: asOf}, nil
}

func (v *sftpView) had(info objectInfo) bool { return !info.received.After(v.asOf) }

func (v *sftpView) open(ctx context.Context, ref objectRef, end func(int64) int64) (io.ReadSeekCloser, objectInfo, error) {
	if ref.kind == "locks" {
		return nil, objectInfo{}, os.ErrNotExist
	}
	reader, info, err := v.o.open(ctx, ref, end)
	if err == nil && v.had(info) {
		return reader, info, nil
	}
	if err == nil {
		err = errors.Join(os.ErrNotExist, reader.Close())
	}
	if !notExist(err) || !hasHistoricalTrash(ref.kind) {
		return nil, objectInfo{}, err
	}
	c, err := v.o.connect(ctx)
	if err != nil {
		return nil, objectInfo{}, v.o.result("read", err)
	}
	days, err := v.o.trashFolders(ctx, c, trashDayOf(v.asOf))
	if err != nil {
		return nil, objectInfo{}, err
	}
	for _, day := range days {
		reader, info, err := v.o.openPath(ctx, v.o.trashed(day, ref.kind, ref.name), end)
		if notExist(err) {
			continue
		}
		if err != nil {
			return nil, objectInfo{}, err
		}
		if v.had(info) {
			return reader, info, nil
		}
		_ = reader.Close()
	}
	return nil, objectInfo{}, os.ErrNotExist
}

// list reads the live files first: one that maintenance moves to the trash meanwhile is then found there.
func (v *sftpView) list(ctx context.Context, kind string, _ bool, visit func(string, int64) error) error {
	if kind == "locks" {
		return nil
	}
	// The first eight bytes of each live name, the hash of the file, tell it apart in little memory.
	var live []uint64
	if err := v.o.walk(ctx, kind, func(ref objectRef, info objectInfo) error {
		if !v.had(info) {
			return nil
		}
		if hasHistoricalTrash(kind) {
			live = append(live, namePrefix(ref.name))
		}
		return visit(ref.name, info.size)
	}); err != nil || !hasHistoricalTrash(kind) {
		return err
	}
	slices.Sort(live)
	c, err := v.o.connect(ctx)
	if err != nil {
		return v.o.result("list", err)
	}
	days, err := v.o.trashFolders(ctx, c, trashDayOf(v.asOf))
	if err != nil {
		return err
	}
	deleted := map[string]int64{}
	if err := v.o.visitTrash(ctx, c, days, []string{kind}, func(_ string, ref objectRef, info objectInfo) error {
		if _, listed := slices.BinarySearch(live, namePrefix(ref.name)); listed || !v.had(info) {
			return nil
		}
		if len(deleted) == maxTrashNames {
			return errTrashTooLarge
		}
		deleted[ref.name] = info.size
		return nil
	}); err != nil {
		return err
	}
	for name, size := range deleted {
		if err := visit(name, size); err != nil {
			return err
		}
	}
	return nil
}

func namePrefix(name string) uint64 {
	prefix, _ := strconv.ParseUint(name[:16], 16, 64) // A checked name: 64 hex digits.
	return prefix
}
