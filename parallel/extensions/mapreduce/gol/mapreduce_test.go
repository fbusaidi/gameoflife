package gol

import (
	"fmt"
	"reflect"
	"testing"

	"uk.ac.bris.cs/gameoflife/util"
)

func TestMapReduceMatchesSequential(t *testing.T) {
	for _, size := range [][2]int{{2, 1}, {7, 5}, {16, 9}, {35, 17}, {129, 65}} {
		for _, threads := range []int{1, 3, 8} {
			t.Run(fmt.Sprintf("%dx%d/%d", size[0], size[1], threads), func(t *testing.T) {
				width, height := size[0], size[1]
				world := generateBenchmarkWorld(width, height, 42)
				for turn := 1; turn <= 10; turn++ {
					before := cloneBenchmarkWorld(world)
					want := calculateNextWorld(before, width, height)
					events := make(chan Event, width*height)
					calculateNextWorldParallel(world, width, height, threads, events, turn)
					close(events)
					if !reflect.DeepEqual(world, want) {
						t.Fatalf("turn %d differs from sequential result", turn)
					}
					seen := make(map[util.Cell]bool)
					for event := range events {
						e := event.(CellsFlipped)
						if e.CompletedTurns != turn {
							t.Fatalf("event turn = %d, want %d", e.CompletedTurns, turn)
						}
						for _, cell := range e.Cells {
							if seen[cell] || before[cell.Y][cell.X] == want[cell.Y][cell.X] {
								t.Fatalf("duplicate or unchanged flipped cell: %v", cell)
							}
							seen[cell] = true
						}
					}
					for y := range height {
						for x := range width {
							if (before[y][x] != want[y][x]) != seen[util.Cell{X: x, Y: y}] {
								t.Fatalf("incorrect flip coverage at (%d, %d)", x, y)
							}
						}
					}
				}
			})
		}
	}
}

func TestWorkerSmallBufferPreservesInput(t *testing.T) {
	world := generateBenchmarkWorld(65, 17, 42)
	before := cloneBenchmarkWorld(world)
	want := calculateNextWorld(before, 65, 17)
	flips := make(chan []util.Cell, 1)
	go func() {
		worker(world, 0, 17, 65, 17, flips)
		close(flips)
	}()
	got := cloneBenchmarkWorld(world)
	for batch := range flips {
		for _, cell := range batch {
			got[cell.Y][cell.X] ^= 1
		}
	}
	if !reflect.DeepEqual(world, before) {
		t.Fatal("worker modified its input")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("worker flips differ from sequential result")
	}
}

func TestWorkerBatchesOwnStorage(t *testing.T) {
	// All live cells die: exercise two full batches and a partial batch,
	// including the SIMD tail column. Retain batches until the worker exits
	// so reusing a sent backing array is detected even without a data race.
	const width, height = 65, 33
	world := makeWorld(width, height)
	for y := range world {
		for x := range world[y] {
			world[y][x] = 1
		}
	}
	before := cloneBenchmarkWorld(world)
	flips := make(chan []util.Cell, 1)
	go func() {
		worker(world, 0, height, width, height, flips)
		close(flips)
	}()
	var batches [][]util.Cell
	for batch := range flips {
		batches = append(batches, batch)
	}
	if len(batches) != 3 {
		t.Fatalf("got %d batches, want 3", len(batches))
	}
	index := 0
	for i, batch := range batches {
		wantLen := min(flipBuf, width*height-index)
		if len(batch) != wantLen {
			t.Fatalf("batch %d has %d cells, want %d", i, len(batch), wantLen)
		}
		for _, cell := range batch {
			want := util.Cell{X: index % width, Y: index / width}
			if cell != want {
				t.Fatalf("cell %d = %v, want %v", index, cell, want)
			}
			index++
		}
	}
	if !reflect.DeepEqual(world, before) {
		t.Fatal("worker modified its input")
	}
}
