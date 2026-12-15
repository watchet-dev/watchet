//go:build !race

package backups_test

// raceEnabled reports a -race build. The race detector drops pooled buffers at random, so allocation totals say
// nothing about streaming there; local runs without -race keep that check.
const raceEnabled = false
