//go:build !amd64 && !arm64

package gol

import "unsafe"

// Pure-Go fallback for archs without an asm version (see simd_neighbours.go).
func countAliveNeighbourRows(
	upper, middle, lower, output *byte,
	changemask *byte,
	width int,
) {
	u := unsafe.Slice(upper, width)
	m := unsafe.Slice(middle, width)
	b := unsafe.Slice(lower, width)

	out := unsafe.Slice(output, width)
	mask := unsafe.Slice(changemask, width)

	for x := 0; x < width; x++ {
		alive := uint8(0)

		switch countAliveNeighbours(u, m, b, x, width) {
		case 3:
			alive = 1
		case 2:
			alive = m[x]
		}

		out[x] = alive
		mask[x] = alive ^ m[x]
	}
}
