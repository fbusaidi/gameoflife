//go:build amd64 || arm64

package gol

// upper middle and lower rows, output is the new world middle row.
// Implemented in simd_neighbours_{amd64,arm64}.s; other archs use simd_neighbours_generic.go.
//
//go:noescape
func countAliveNeighbourRows(upper, middle, lower, output *byte, changemask *byte, width int)
