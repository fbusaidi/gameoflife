package gol

import (
	"encoding/binary"
	"fmt"
	"sync"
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

func worker(world [][]uint8, startY, endY, width, height int, flips chan<- []util.Cell) {
	row := make([]uint8, width)
	mask := make([]uint8, width)
	batchSize := min(flipBuf, (endY-startY)*width)
	var batch []util.Cell
	emit := func(cell util.Cell) {
		if batch == nil {
			batch = make([]util.Cell, 0, batchSize)
		}
		batch = append(batch, cell)
		if len(batch) == batchSize {
			flips <- batch
			// Ownership passes to the collector; never overwrite a sent batch.
			batch = nil
		}
	}
	for y := startY; y < endY; y++ {
		uy := (y - 1 + height) % height
		by := (y + 1) % height

		u := world[uy]
		m := world[y]
		b := world[by]
		countAliveNeighbourRows(&u[0], &m[0], &b[0], &row[0], &mask[0], width)
		for x := 0; x+7 < width; x += 8 {
			if binary.LittleEndian.Uint64(mask[x:]) == 0 {
				continue
			}
			for i := range 8 {
				if mask[x+i] != 0 {
					emit(util.Cell{X: x + i, Y: y})
				}
			}
		}
		for x := width &^ 7; x < width; x++ {
			if mask[x] != 0 {
				emit(util.Cell{X: x, Y: y})
			}
		}
	}
	if len(batch) > 0 {
		flips <- batch[:len(batch):len(batch)]
	}
}

func calculateNextWorldParallel(world [][]uint8, width, height, threads int, events chan<- Event, turn int) {
	if threads < 1 {
		threads = 1
	}
	flips := make(chan []util.Cell, threads)
	var workers sync.WaitGroup
	baseHeight := height / threads
	extraRows := height % threads
	startY := 0

	for i := 0; i < threads; i++ {
		stripHeight := baseHeight
		if i < extraRows {
			stripHeight++
		}
		endY := startY + stripHeight
		workers.Add(1)
		go func(startY, endY int) {
			defer workers.Done()
			worker(world, startY, endY, width, height, flips)
		}(startY, endY)
		startY = endY
	}
	go func() {
		workers.Wait()
		close(flips)
	}()

	batches := make([][]util.Cell, 0, threads)
	for batch := range flips {
		batches = append(batches, batch)
	}
	// Channel closure is the barrier: every worker has stopped reading world.
	for _, batch := range batches {
		for _, cell := range batch {
			world[cell.Y][cell.X] ^= 1
		}
	}
	for _, batch := range batches {
		events <- CellsFlipped{CompletedTurns: turn, Cells: batch}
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
		calculateNextWorldParallel(
			world,
			p.ImageWidth,
			p.ImageHeight,
			p.Threads,
			c.events,
			turn+1, // actual current turn instead of "prev turn" in context of computation
		)
		turn++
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
