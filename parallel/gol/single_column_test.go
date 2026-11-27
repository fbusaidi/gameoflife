package gol

import "testing"

func TestSingleColumnKernel(t *testing.T) {
	for bits := byte(0); bits < 8; bits++ {
		upper, middle, lower := [3]byte{0, bits & 1, 0}, [3]byte{0, (bits >> 1) & 1, 0}, [3]byte{0, bits >> 2, 0}
		var next, flip byte
		countAliveNeighbourRows(&upper[1], &middle[1], &lower[1], &next, &flip, 1)
		// A live middle survives only in isolation. A dead middle needs exactly one live adjacent row.
		want := middle[1]
		if upper[1]+lower[1] != 0 {
			want = (upper[1] ^ lower[1]) & (1 - middle[1])
		}
		if next != want || flip != (want^middle[1]) {
			t.Fatalf("row bits %03b: next=%d flip=%d, want %d %d", bits, next, flip, want, want^middle[1])
		}
	}
}
