//go:build amd64 || arm64

package gol

func countAliveNeighbourRows(upper, middle, lower, output *byte, changemask *byte, width int) {
	if width == 1 {
		// Horizontal wrapping maps all three columns onto the same cell.
		current := *middle
		neighbours := 3*(*upper) + 2*current + 3*(*lower)
		var next byte
		if neighbours == 3 || (neighbours == 2 && current == 1) {
			next = 1
		}
		*output = next
		*changemask = next ^ current
		return
	}
	countAliveNeighbourRowsSIMD(upper, middle, lower, output, changemask, width)
}

//go:noescape
func countAliveNeighbourRowsSIMD(upper, middle, lower, output *byte, changemask *byte, width int)
