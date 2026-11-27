package worker

import (
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
)

// Strip contains one upper halo row, the owned rows, then one lower halo row.
// StartY and EndY are global coordinates and the owned range is [StartY, EndY).
type Request struct {
	Strip    [][]uint8
	StartY   int
	EndY     int
	Threads  int
	Shutdown bool
}

type Response struct {
	Rows  [][]uint8
	Error string
}

var (
	shutdown     = make(chan struct{})
	shutdownOnce sync.Once
)

func makeWorld(width, height int) [][]uint8 {
	data := make([]uint8, width*height)
	world := make([][]uint8, height)
	for y := 0; y < height; y++ {
		world[y] = data[y*width : (y+1)*width]
	}
	return world
}

func countNeighbours(upper, middle, lower []uint8, x int) int {
	width := len(middle)
	left := x - 1
	if left < 0 {
		left = width - 1
	}
	right := x + 1
	if right == width {
		right = 0
	}
	return int(upper[left]) + int(upper[x]) + int(upper[right]) +
		int(middle[left]) + int(middle[right]) +
		int(lower[left]) + int(lower[x]) + int(lower[right])
}

func Compute(request Request) ([][]uint8, error) {
	ownedHeight := request.EndY - request.StartY
	if ownedHeight < 1 {
		return nil, errors.New("owned strip must contain at least one row")
	}
	if len(request.Strip) != ownedHeight+2 {
		return nil, fmt.Errorf("strip has %d rows, expected %d including halos", len(request.Strip), ownedHeight+2)
	}
	width := len(request.Strip[0])
	if width == 0 {
		return nil, errors.New("strip width must be positive")
	}
	for _, row := range request.Strip {
		if len(row) != width {
			return nil, errors.New("strip rows have different widths")
		}
	}

	threads := request.Threads
	if threads < 1 {
		threads = 1
	}
	if threads > ownedHeight {
		threads = ownedHeight
	}
	result := makeWorld(width, ownedHeight)
	baseHeight := ownedHeight / threads
	extraRows := ownedHeight % threads
	localStart := 0
	var wait sync.WaitGroup

	for i := 0; i < threads; i++ {
		partHeight := baseHeight
		if i < extraRows {
			partHeight++
		}
		localEnd := localStart + partHeight
		wait.Add(1)
		go func(start, end int) {
			defer wait.Done()
			for ownedY := start; ownedY < end; ownedY++ {
				stripY := ownedY + 1
				upper := request.Strip[stripY-1]
				middle := request.Strip[stripY]
				lower := request.Strip[stripY+1]
				for x := 0; x < width; x++ {
					neighbours := countNeighbours(upper, middle, lower, x)
					if neighbours == 3 || (neighbours == 2 && middle[x] == 1) {
						result[ownedY][x] = 1
					}
				}
			}
		}(localStart, localEnd)
		localStart = localEnd
	}
	wait.Wait()
	return result, nil
}

func handleConn(conn net.Conn) {
	defer conn.Close()
	decoder := gob.NewDecoder(conn)
	encoder := gob.NewEncoder(conn)
	for {
		var request Request
		if err := decoder.Decode(&request); err != nil {
			if !errors.Is(err, io.EOF) {
				log.Printf("decode request: %v", err)
			}
			return
		}
		if request.Shutdown {
			_ = encoder.Encode(Response{})
			shutdownOnce.Do(func() { close(shutdown) })
			return
		}
		rows, err := Compute(request)
		response := Response{Rows: rows}
		if err != nil {
			response.Error = err.Error()
		}
		if err := encoder.Encode(response); err != nil {
			return
		}
	}
}

func Accept(address string) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	go func() {
		<-shutdown
		_ = listener.Close()
	}()
	log.Printf("Worker listening on %s", address)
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
		go handleConn(conn)
	}
}
