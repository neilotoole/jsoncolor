//go:build goexperiment.jsonv2 && !race

package json

// raceEnabled reports that the race detector is on (see race_test.go).
const raceEnabled = false
