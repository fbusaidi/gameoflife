package gol

import (
	"encoding/gob"
	"fmt"
	"net"
	"os"
	"uk.ac.bris.cs/gameoflife/engine"
	"uk.ac.bris.cs/gameoflife/util"
)

const defaultBrokerAddress = "127.0.0.1:8030"

func brokerAddress() string {
	if address := os.Getenv("GOL_BROKER_ADDR"); address != "" {
		return address
	}
	return defaultBrokerAddress
}

func outputPGM(filename string, turn int, world [][]uint8, p Params, c distributorChannels) {
	c.ioCommand <- ioOutput
	c.ioFilename <- filename
	for y := 0; y < p.ImageHeight; y++ {
		c.ioOutput <- world[y]
	}
	c.ioCommand <- ioCheckIdle
	<-c.ioIdle
	c.events <- ImageOutputComplete{CompletedTurns: turn, Filename: filename}
}

func localDistributor(p Params, c distributorChannels) {
	c.ioCommand <- ioInput
	c.ioFilename <- fmt.Sprintf("%vx%v", p.ImageWidth, p.ImageHeight)
	initialWorld := engine.MakeWorld(p.ImageWidth, p.ImageHeight)
	for y := 0; y < p.ImageHeight; y++ {
		for x := 0; x < p.ImageWidth; x++ {
			initialWorld[y][x] = <-c.ioInput
		}
	}

	// The GUI/test harness needs the initial live cells before Executing.
	initialAlive := make([]util.Cell, 0)
	for y := 0; y < p.ImageHeight; y++ {
		for x := 0; x < p.ImageWidth; x++ {
			if initialWorld[y][x] == 1 {
				initialAlive = append(initialAlive, util.Cell{X: x, Y: y})
			}
		}
	}
	c.events <- CellsFlipped{CompletedTurns: 0, Cells: initialAlive}

	conn, err := net.Dial("tcp", brokerAddress())
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot connect to the broker at %s: %v (start the workers and the broker first, see RUNNING.md; set GOL_BROKER_ADDR if it runs elsewhere)\n", brokerAddress(), err)
		os.Exit(1)
	}
	defer conn.Close()

	encoder := gob.NewEncoder(conn)
	decoder := gob.NewDecoder(conn)

	initialPaused := false
	var earlyKey rune
	if c.keyPresses != nil {
		select {
		case key := <-c.keyPresses:
			if key == 'p' {
				initialPaused = true
			} else {
				earlyKey = key
			}
		default:
		}
	}
	if err := encoder.Encode(engine.EngineRequest{
		World:         initialWorld,
		Turns:         p.Turns,
		Threads:       p.Threads,
		InitialPaused: initialPaused,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "cannot send the game to the broker at %s: %v\n", brokerAddress(), err)
		os.Exit(1)
	}
	switch earlyKey {
	case 's', 'q', 'k':
		_ = encoder.Encode(engine.EngineKeyPress{Key: earlyKey})
	}

	keyDone := make(chan struct{})
	if c.keyPresses != nil {
		go func() {
			for {
				select {
				case <-keyDone:
					return
				case key, ok := <-c.keyPresses:
					if !ok {
						return
					}
					switch key {
					case 's', 'p', 'q', 'k':
						if err := encoder.Encode(engine.EngineKeyPress{Key: key}); err != nil {
							return
						}
					}
				}
			}
		}()
	}
	defer close(keyDone)

	finalWorld := initialWorld
	completed := 0
	paused := false
	started := false
	for {
		var response engine.EngineResponse
		if err := decoder.Decode(&response); err != nil {
			fmt.Fprintf(os.Stderr, "lost connection to the broker at %s: %v (a worker may be unreachable or has stopped; check the broker log)\n", brokerAddress(), err)
			os.Exit(1)
		}
		completed = response.CompletedTurns

		// Report Executing only once the broker has the game: sending the board
		// to a remote broker can take longer than the keyboard tests wait.
		if !started {
			started = true
			c.events <- StateChange{CompletedTurns: 0, NewState: Executing}
			if !response.Paused {
				continue
			}
		}

		if response.Saved {
			filename := fmt.Sprintf("%vx%vx%v", p.ImageWidth, p.ImageHeight, completed)
			outputPGM(filename, completed, response.World, p, c)
		}

		if response.Paused != paused {
			paused = response.Paused
			state := Executing
			if paused {
				state = Paused
				fmt.Printf("Turn %d\n", completed)
			} else {
				fmt.Println("Continuing")
			}
			c.events <- StateChange{CompletedTurns: completed, NewState: state}
		}

		if response.Done {
			finalWorld = response.World
			break
		}

		if !response.Saved {
			c.events <- AliveCellsCount{
				CompletedTurns: response.CompletedTurns,
				CellsCount:     response.AliveCells,
			}
		}
	}

	alive := make([]util.Cell, 0)
	for y := 0; y < p.ImageHeight; y++ {
		for x := 0; x < p.ImageWidth; x++ {
			if finalWorld[y][x] == 1 {
				alive = append(alive, util.Cell{X: x, Y: y})
			}
		}
	}
	c.events <- FinalTurnComplete{CompletedTurns: completed, Alive: alive}

	filename := fmt.Sprintf("%vx%vx%v", p.ImageWidth, p.ImageHeight, completed)
	outputPGM(filename, completed, finalWorld, p, c)
	c.events <- StateChange{CompletedTurns: completed, NewState: Quitting}
	close(c.events)
}
