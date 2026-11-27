package gol

import (
	"fmt"
	"reflect"
	"testing"

	"uk.ac.bris.cs/gameoflife/util"
)

func TestParallelStrips(t *testing.T) {
	// Cover uneven strips, empty strips, SIMD rows and scalar tails.
	for _, width := range []int{2, 7, 16, 19, 65} {
		for _, threads := range []int{1, 3, 8} {
			t.Run(fmt.Sprintf("width=%d/threads=%d", width, threads), func(t *testing.T) {
				const height = 5
				world := generateBenchmarkWorld(width, height, 42)
				var previous, snapshots [][][]uint8
				for turn := 1; turn <= 4; turn++ {
					previous = append(previous, world)
					snapshots = append(snapshots, cloneBenchmarkWorld(world))
					want := calculateNextWorld(world, width, height)
					events := make(chan Event, width*height)
					next := make([][]uint8, height)
					calculateNextWorldParallel(world, next, width, height, threads, events, turn)
					close(events)
					if !reflect.DeepEqual(next, want) {
						t.Fatalf("turn %d: parallel world differs from sequential world", turn)
					}

					flipped := make(map[util.Cell]bool)
					for event := range events {
						e, ok := event.(CellsFlipped)
						if !ok || e.CompletedTurns != turn {
							t.Fatalf("turn %d: unexpected event %#v", turn, event)
						}
						for _, cell := range e.Cells {
							if cell.X < 0 || cell.X >= width || cell.Y < 0 || cell.Y >= height {
								t.Fatalf("invalid flip coordinates: %v", cell)
							}
							if flipped[cell] {
								t.Fatalf("duplicate flip: %v", cell)
							}
							flipped[cell] = true
						}
					}
					for y := range height {
						for x := range width {
							if flipped[util.Cell{X: x, Y: y}] != (world[y][x] != want[y][x]) {
								t.Fatalf("turn %d: incorrect flip at (%d, %d)", turn, x, y)
							}
						}
					}
					for i := range previous {
						if !reflect.DeepEqual(previous[i], snapshots[i]) {
							t.Fatalf("turn %d: modified board from turn %d", turn, i)
						}
					}
					world = next
				}
			})
		}
	}
}
