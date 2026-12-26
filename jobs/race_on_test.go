//go:build race && (!js || !wasm)

package jobs

// raceOn is true under the race detector, which makes everything ten to a hundred
// times slower: a time measured there says nothing about the code.
const raceOn = true
