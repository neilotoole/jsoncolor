//go:build goexperiment.jsonv2 && race

package json

// raceEnabled reports that the race detector is on, for the tests Go skips
// with internal/race, which a copy can't import.
const raceEnabled = true
