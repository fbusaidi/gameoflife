package gol

import (
	"encoding/binary"
	"fmt"
	"time"

	"uk.ac.bris.cs/gameoflife/util"
)

type distributorChannels struct {
	events     chan<- Event
	ioCommand  chan<- ioCommand
	ioIdle     <-chan bool
	ioFilename chan<- string
	ioOutput   chan<- []uint8
	ioInput    <-chan uint8
	keyPresses <-chan rune
}

const flipBuf = 1024

type workerResult struct {
	startY int
	strip  [][]uint8
}

// makeWorld creates an empty world with the requested dimensions.
func makeWorld(width, height int) [][]uint8 {
	t := make([]uint8, height*width)
	world := make([][]uint8, height)
	for y := range height {
		world[y] = t[y*width : (y+1)*width]
	}
	return world
}

// countAliveNeighbours counts the eight neighbours around a cell.
// checks for overflow and also speeds up compared to old by prefetching cols
func countAliveNeighbours(u, m, b []uint8, x, width int) int {
	lx, rx := x-1, x+1
	if lx < 0 {
		lx = width - 1
	}
	if rx == width {
		rx = 0
	}
	sum :=
		int(u[lx]) + int(u[x]) + int(u[rx]) +
			int(m[lx]) + int(m[rx]) +
			int(b[lx]) + int(b[x]) + int(b[rx])

	return sum
}

// calculateNextWorld applies one turn of the Game of Life sequentially.
func calculateNextWorld(world [][]uint8, width, height int) [][]uint8 {
	nextWorld := makeWorld(width, height)
	for y := range height {
		uy := (y - 1 + height) % height
		by := (y + 1) % height

		u := world[uy]
		m := world[y]
		b := world[by]
		for x := range width {
			aliveNeighbours := countAliveNeighbours(u, m, b, x, width)
			if world[y][x] == 1 {
				if aliveNeighbours == 2 || aliveNeighbours == 3 {
					nextWorld[y][x] = 1
				}
			} else if aliveNeighbours == 3 {
				nextWorld[y][x] = 1
			}
		}
	}
	return nextWorld
}

// worker owns a fresh output strip and only reads the previous generation.
func worker(world [][]uint8, startY, endY, width, height int, results chan<- workerResult, events chan<- Event, turn int) {
	strip := makeWorld(width, endY-startY)
	minS := min((endY-startY)*width, flipBuf)
	buf := make([]util.Cell, 0, minS)
	n := 0
	mask := make([]uint8, width)
	for y := startY; y < endY; y++ {
		uy := (y - 1 + height) % height
		by := (y + 1) % height

		u := world[uy]
		m := world[y]
		b := world[by]
		row := strip[y-startY]
		// asm writes the next row into row and old^new into mask, see simd_neighbours_*.s
		countAliveNeighbourRows(&u[0], &m[0], &b[0], &row[0], &mask[0], width)
		for x := 0; x+7 < width; x += 8 {
			// one 8-byte load instead of 8 byte loads
			if binary.LittleEndian.Uint64(mask[x:]) == 0 {
				continue
			}

			for i := range 8 {
				if mask[x+i] != 0 {
					buf = append(buf, util.Cell{
						X: x + i,
						Y: y,
					})
					n++
					if n == minS {
						events <- CellsFlipped{
							CompletedTurns: turn,
							Cells:          buf,
						}
						buf = make([]util.Cell, 0, minS)
						n = 0
					}
				}
			}
		}

		// tail
		for x := width &^ 7; x < width; x++ {
			if mask[x] != 0 {
				buf = append(buf, util.Cell{
					X: x,
					Y: y,
				})
				n++
				if n == minS {
					events <- CellsFlipped{
						CompletedTurns: turn,
						Cells:          buf,
					}
					buf = make([]util.Cell, 0, minS)
					n = 0
				}
			}
		}
	}
	if n > 0 {
		events <- CellsFlipped{
			CompletedTurns: turn,
			Cells:          buf[:n],
		}
	}
	results <- workerResult{startY: startY, strip: strip}
}

// calculateNextWorldParallel splits rows into strips whose heights differ by at most one.
func calculateNextWorldParallel(world, nextWorld [][]uint8, width, height, threads int, events chan<- Event, turn int) {
	if threads < 1 {
		threads = 1
	}
	results := make(chan workerResult, threads)
	baseHeight := height / threads
	extraRows := height % threads
	startY := 0

	for i := 0; i < threads; i++ {
		stripHeight := baseHeight
		if i < extraRows {
			stripHeight++
		}
		endY := startY + stripHeight
		go worker(world, startY, endY, width, height, results, events, turn)
		startY = endY
	}
	for i := 0; i < threads; i++ {
		result := <-results
		// Assemble row references; no cell data is copied.
		copy(nextWorld[result.startY:], result.strip)

	}

}

// getAliveCells converts the finished world into the format expected by
// FinalTurnComplete and the testing framework.
func getAliveCells(world [][]uint8, width, height int) []util.Cell {
	alive := make([]util.Cell, 0)
	for y := range height {
		for x := range width {
			if world[y][x] == 1 {
				alive = append(alive, util.Cell{X: x, Y: y})
			}
		}
	}
	return alive
}

// function to make image
func makeImage(
	filename string,
	turn int,
	world [][]uint8,
	p Params,
	c distributorChannels,
) {
	c.ioCommand <- ioOutput
	c.ioFilename <- filename

	for y := 0; y < p.ImageHeight; y++ {
		c.ioOutput <- world[y]
	}

	c.ioCommand <- ioCheckIdle
	<-c.ioIdle

	c.events <- ImageOutputComplete{
		CompletedTurns: turn,
		Filename:       filename,
	}
}

// distributor divides the work between workers and interacts with other goroutines.
func distributor(p Params, c distributorChannels) {
	world := makeWorld(p.ImageWidth, p.ImageHeight)

	c.ioCommand <- ioInput
	c.ioFilename <- fmt.Sprintf("%vx%v", p.ImageWidth, p.ImageHeight)
	for y := 0; y < p.ImageHeight; y++ {
		for x := 0; x < p.ImageWidth; x++ {
			world[y][x] = <-c.ioInput
		}
	}

	// ticker goroutine requests number of alive cells
	aliveReq := make(chan chan AliveCellsCount)
	// signals end of simulation therefore ticker should stop
	done := make(chan struct{})
	// signal termination of ticker goroutine
	tickerDone := make(chan struct{})
	turn := 0
	// initialize cells flipped
	c.events <- CellsFlipped{CompletedTurns: 0, Cells: getAliveCells(world, p.ImageWidth, p.ImageHeight)}
	c.events <- StateChange{turn, Executing}
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		defer close(tickerDone)

		for {
			select {
			// simulation ends
			case <-done:
				return

			// ticker signal recieved
			case <-ticker.C:
				// request number of alive cells
				reply := make(chan AliveCellsCount)

				select {
				case aliveReq <- reply:
				case <-done:
					return
				}

				var report AliveCellsCount

				select {
				case report = <-reply:
				case <-done:
					return
				}

				select {
				case c.events <- AliveCellsCount{
					CompletedTurns: report.CompletedTurns,
					CellsCount:     report.CellsCount,
				}:
				case <-done:
					return
				}
			}
		}
	}()

	quit := false
	for turn < p.Turns {

		// check whether number of alive cells has been requested by ticker
		select {
		//keypress has been active
		case ch := <-c.keyPresses:
			switch ch {
			case 's':
				filename := fmt.Sprintf("%vx%vx%v", p.ImageWidth, p.ImageHeight, turn)
				makeImage(filename, turn, world, p, c)
			case 'q':
				quit = true
			case 'p':
				c.events <- StateChange{turn, Paused}
				// block until unpaused
				for paused := true; paused; {
					switch <-c.keyPresses {
					case 'p':
						paused = false
					case 's':
						filename := fmt.Sprintf("%vx%vx%v", p.ImageWidth, p.ImageHeight, turn)
						makeImage(filename, turn, world, p, c)
					case 'q':
						paused, quit = false, true
					}
				}
				if !quit {
					c.events <- StateChange{turn, Executing}
				}
			}
		case reply := <-aliveReq:
			reply <- AliveCellsCount{
				CompletedTurns: turn,
				CellsCount:     len(getAliveCells(world, p.ImageWidth, p.ImageHeight)),
			}
		default: // continue if no requests
		}

		if quit {
			break
		}
		nextWorld := make([][]uint8, p.ImageHeight)
		calculateNextWorldParallel(
			world,
			nextWorld,
			p.ImageWidth,
			p.ImageHeight,
			p.Threads,
			c.events,
			turn+1, // actual current turn instead of "prev turn" in context of computation
		)
		turn++
		world = nextWorld
		c.events <- TurnComplete{CompletedTurns: turn}
	}

	// check if ticker is waiting for response after simulatio ends
	select {
	case reply := <-aliveReq:
		reply <- AliveCellsCount{
			CompletedTurns: turn,
			CellsCount:     len(getAliveCells(world, p.ImageWidth, p.ImageHeight)),
		}
	default:
	}

	close(done)
	<-tickerDone

	alive := getAliveCells(world, p.ImageWidth, p.ImageHeight)
	c.events <- FinalTurnComplete{CompletedTurns: turn, Alive: alive}

	// Output the final board state as a PGM image.
	filename := fmt.Sprintf("%vx%vx%v", p.ImageWidth, p.ImageHeight, turn)
	makeImage(filename, turn, world, p, c)
	c.events <- StateChange{turn, Quitting}
	close(c.events)
}
