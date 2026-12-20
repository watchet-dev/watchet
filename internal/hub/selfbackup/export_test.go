package selfbackup

import "testing"

// SetDatabaseLimit lowers the database cap for one test. Tests that call it do not run in parallel.
func SetDatabaseLimit(t testing.TB, limit int64) {
	previous := databaseLimit
	databaseLimit = limit
	t.Cleanup(func() { databaseLimit = previous })
}
