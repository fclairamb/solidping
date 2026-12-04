//go:build !race

package checkjs

// raceEnabled reports whether the test binary runs under Go's race detector.
const raceEnabled = false
