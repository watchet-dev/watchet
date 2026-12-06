package metrics

import "syscall"

type linuxStatFS struct{}

func (linuxStatFS) StatFS(mount string) (DiskStats, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(mount, &st); err != nil {
		return DiskStats{}, err
	}
	if st.Frsize <= 0 {
		return DiskStats{}, errMalformed
	}
	return DiskStats{
		Blocks: st.Blocks, Free: st.Bfree, Available: st.Bavail, Fragment: uint64(st.Frsize),
		Files: st.Files, FreeFiles: st.Ffree,
	}, nil
}
