package engine

import (
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"
	"uk.ac.bris.cs/gameoflife/worker"
)

// EngineRequest starts one completely fresh game at the broker.
type EngineRequest struct {
	World   [][]uint8
	Turns   int
	Threads       int
	InitialPaused bool
}

type EngineKeyPress struct {
	Key rune
}

type EngineResponse struct {
	World          [][]uint8
	CompletedTurns int
	AliveCells     int
	Done           bool
	Saved          bool
	Paused         bool
}

type workerClient struct {
	address string
	conn    net.Conn
	encoder *gob.Encoder
	decoder *gob.Decoder
}

type Broker struct {
	workerAddresses []string
}

var (
	shutdown     = make(chan struct{})
	shutdownOnce sync.Once
)

func MakeWorld(width, height int) [][]uint8 {
	data := make([]uint8, width*height)
	world := make([][]uint8, height)
	for y := 0; y < height; y++ {
		world[y] = data[y*width : (y+1)*width]
	}
	return world
}

func NewBroker(workerAddresses []string) (*Broker, error) {
	clean := make([]string, 0, len(workerAddresses))
	for _, address := range workerAddresses {
		if address != "" {
			clean = append(clean, address)
		}
	}
	if len(clean) == 0 {
		return nil, errors.New("at least one worker address is required")
	}
	return &Broker{workerAddresses: clean}, nil
}

func (b *Broker) dialWorkers(count int) ([]*workerClient, error) {
	clients := make([]*workerClient, 0, count)
	for i := 0; i < count; i++ {
		address := b.workerAddresses[i]
		conn, err := net.Dial("tcp", address)
		if err != nil {
			closeWorkers(clients)
			return nil, fmt.Errorf("dial worker %s: %w", address, err)
		}
		clients = append(clients, &workerClient{
			address: address,
			conn:    conn,
			encoder: gob.NewEncoder(conn),
			decoder: gob.NewDecoder(conn),
		})
	}
	return clients, nil
}

func closeWorkers(clients []*workerClient) {
	for _, client := range clients {
		_ = client.conn.Close()
	}
}

func copyWorld(world [][]uint8) [][]uint8 {
	if len(world) == 0 {
		return nil
	}
	copyOfWorld := MakeWorld(len(world[0]), len(world))
	for y := range world {
		copy(copyOfWorld[y], world[y])
	}
	return copyOfWorld
}

func aliveCount(world [][]uint8) int {
	count := 0
	for y := range world {
		for x := range world[y] {
			if world[y][x] == 1 {
				count++
			}
		}
	}
	return count
}

func makeStrip(world [][]uint8, startY, endY int) [][]uint8 {
	height := len(world)
	ownedHeight := endY - startY
	strip := MakeWorld(len(world[0]), ownedHeight+2)
	copy(strip[0], world[(startY-1+height)%height])
	for localY := 0; localY < ownedHeight; localY++ {
		copy(strip[localY+1], world[startY+localY])
	}
	copy(strip[ownedHeight+1], world[endY%height])
	return strip
}

type stripResult struct {
	startY int
	endY   int
	rows   [][]uint8
	err    error
}

func nextWorld(world [][]uint8, threads int, clients []*workerClient) ([][]uint8, error) {
	height := len(world)
	width := len(world[0])
	used := len(clients)
	results := make(chan stripResult, used)
	baseHeight := height / used
	extraRows := height % used
	startY := 0

	for i, client := range clients {
		stripHeight := baseHeight
		if i < extraRows {
			stripHeight++
		}
		endY := startY + stripHeight
		request := worker.Request{
			Strip:   makeStrip(world, startY, endY),
			StartY: startY,
			EndY:   endY,
			Threads: threads,
		}
		go func(client *workerClient, request worker.Request, start, end int) {
			if err := client.encoder.Encode(request); err != nil {
				results <- stripResult{err: fmt.Errorf("send to %s: %w", client.address, err)}
				return
			}
			var response worker.Response
			if err := client.decoder.Decode(&response); err != nil {
				results <- stripResult{err: fmt.Errorf("receive from %s: %w", client.address, err)}
				return
			}
			if response.Error != "" {
				results <- stripResult{err: fmt.Errorf("worker %s: %s", client.address, response.Error)}
				return
			}
			results <- stripResult{startY: start, endY: end, rows: response.Rows}
		}(client, request, startY, endY)
		startY = endY
	}

	next := MakeWorld(width, height)
	for range used {
		result := <-results
		if result.err != nil {
			return nil, result.err
		}
		if len(result.rows) != result.endY-result.startY {
			return nil, fmt.Errorf("worker returned %d rows, expected %d", len(result.rows), result.endY-result.startY)
		}
		for localY, row := range result.rows {
			if len(row) != width {
				return nil, fmt.Errorf("worker returned row width %d, expected %d", len(row), width)
			}
			copy(next[result.startY+localY], row)
		}
	}
	return next, nil
}

func shutdownWorkers(clients []*workerClient) {
	var wait sync.WaitGroup
	for _, client := range clients {
		wait.Add(1)
		go func(client *workerClient) {
			defer wait.Done()
			_ = client.encoder.Encode(worker.Request{Shutdown: true})
			var response worker.Response
			_ = client.decoder.Decode(&response)
		}(client)
	}
	wait.Wait()
}

func (b *Broker) handleConn(conn net.Conn) {
	defer conn.Close()
	decoder := gob.NewDecoder(conn)
	encoder := gob.NewEncoder(conn)

	var request EngineRequest
	if err := decoder.Decode(&request); err != nil {
		if !errors.Is(err, io.EOF) {
			log.Printf("decode controller request: %v", err)
		}
		return
	}
	if len(request.World) == 0 || len(request.World[0]) == 0 {
		log.Print("controller supplied an empty world")
		return
	}
	usedWorkers := min(len(b.workerAddresses), len(request.World))
	clients, err := b.dialWorkers(usedWorkers)
	if err != nil {
		log.Printf("connect workers: %v", err)
		return
	}
	defer closeWorkers(clients)

	commands := make(chan EngineKeyPress, 16)
	controllerGone := make(chan struct{})
	go func() {
		defer close(controllerGone)
		for {
			var command EngineKeyPress
			if err := decoder.Decode(&command); err != nil {
				return
			}
			commands <- command
		}
	}()

	world := copyWorld(request.World)
	completed := 0
	paused := request.InitialPaused
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	send := func(done, saved bool, includeWorld bool) error {
		response := EngineResponse{
			CompletedTurns: completed,
			AliveCells:     aliveCount(world),
			Done:           done,
			Saved:          saved,
			Paused:         paused,
		}
		if includeWorld {
			response.World = copyWorld(world)
		}
		return encoder.Encode(response)
	}

	// Tell the controller the game has started (and whether it is paused).
	if err := send(false, false, false); err != nil {
		return
	}

	handleCommand := func(command EngineKeyPress) (stop, kill bool, err error) {
		switch command.Key {
		case 's':
			err = send(false, true, true)
		case 'q':
			err = send(true, false, true)
			stop = true
		case 'p':
			paused = !paused
			err = send(false, false, false)
		case 'k':
			err = send(true, false, true)
			stop, kill = true, true
		}
		return
	}

	for completed < request.Turns {
		if paused {
			select {
			case <-controllerGone:
				return
			case command := <-commands:
				stop, kill, err := handleCommand(command)
				if err != nil {
					return
				}
				if kill {
					shutdownWorkers(clients)
					shutdownOnce.Do(func() { close(shutdown) })
				}
				if stop {
					return
				}
			case <-ticker.C:
				if err := send(false, false, false); err != nil {
					return
				}
			}
			continue
		}

		select {
		case <-controllerGone:
			return
		case command := <-commands:
			stop, kill, err := handleCommand(command)
			if err != nil {
				return
			}
			if kill {
				shutdownWorkers(clients)
				shutdownOnce.Do(func() { close(shutdown) })
			}
			if stop {
				return
			}
		case <-ticker.C:
			if err := send(false, false, false); err != nil {
				return
			}
		default:
			next, err := nextWorld(world, request.Threads, clients)
			if err != nil {
				log.Printf("distributed turn failed: %v", err)
				return
			}
			world = next
			completed++
		}
	}
	_ = send(true, false, true)
}

func (b *Broker) Accept(address string) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	go func() {
		<-shutdown
		_ = listener.Close()
	}()
	log.Printf("Broker listening on %s with workers %v", address, b.workerAddresses)
	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-shutdown:
				return nil
			default:
				return err
			}
		}
		go b.handleConn(conn)
	}
}

// AcceptConn is retained as a small compatibility wrapper for old launch code.
func AcceptConn(address string, workerAddresses []string) error {
	broker, err := NewBroker(workerAddresses)
	if err != nil {
		return err
	}
	return broker.Accept(address)
}
