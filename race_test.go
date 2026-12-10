//go:build race

package jsoncolor_test

// raceEnabled reports that the race detector is on, under which sync.Pool
// drops some of what is put in it, and so allocations can't be pinned.
const raceEnabled = true
