package backups

import "testing"

// SetMoveLimit lowers the files a repository may have to start its move. Call it before the hub starts.
func SetMoveLimit(t *testing.T, files int) {
	t.Helper()
	before := maxMovedFiles
	maxMovedFiles = files
	t.Cleanup(func() { maxMovedFiles = before })
}
