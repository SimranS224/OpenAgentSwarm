//go:build race

package state

// raceEnabled makes the property tests replay fewer logs under the race detector, which slows them tenfold.
const raceEnabled = true
