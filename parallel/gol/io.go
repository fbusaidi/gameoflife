package gol

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"uk.ac.bris.cs/gameoflife/util"
)

type ioChannels struct {
	command <-chan ioCommand
	idle    chan<- bool

	filename <-chan string
	output   <-chan []uint8
	input    chan<- uint8
}

// ioState is the internal ioState of the io goroutine.
type ioState struct {
	params   Params
	channels ioChannels
}

// ioCommand allows requesting behaviour from the io (pgm) goroutine.
type ioCommand uint8

// This is a way of creating enums in Go.
// It will evaluate to:
//
//	ioOutput 	= 0
//	ioInput 	= 1
//	ioCheckIdle = 2
const (
	ioOutput ioCommand = iota
	ioInput
	ioCheckIdle
)

// writePgmImage receives an array of bytes and writes it to a pgm file.
func (io *ioState) writePgmImage() {
	_ = os.Mkdir("out", os.ModePerm)

	// Request a filename from the distributor.
	filename := <-io.channels.filename
	file, ioError := os.Create("out/" + filename + ".pgm")
	util.Check(ioError)
	defer file.Close()

	w := bufio.NewWriter(file)

	_, _ = w.WriteString("P5\n")
	//_, _ = w.WriteString("# PGM file writer by pnmmodules (https://github.com/owainkenwayucl/pnmmodules).\n")
	_, _ = w.WriteString(strconv.Itoa(io.params.ImageWidth))
	_, _ = w.WriteString(" ")
	_, _ = w.WriteString(strconv.Itoa(io.params.ImageHeight))
	_, _ = w.WriteString("\n")
	_, _ = w.WriteString(strconv.Itoa(255))
	_, _ = w.WriteString("\n")

	// val is the distributor's live world row, so scale into a separate row
	row := make([]byte, io.params.ImageWidth)
	for y := 0; y < io.params.ImageHeight; y++ {
		val := <-io.channels.output
		for x := 0; x < io.params.ImageWidth; x++ {
			row[x] = val[x] * 255
		}
		_, ioError = w.Write(row)
		util.Check(ioError)
	}

	ioError = w.Flush()
	util.Check(ioError)

	ioError = file.Sync()
	util.Check(ioError)

	log.Printf("[IO] File %v.pgm output done", filename)
}

// readPgmImage opens a pgm file and sends its data as an array of bytes.
func (io *ioState) readPgmImage() {

	// Request a filename from the distributor.
	filename := <-io.channels.filename

	data, ioError := os.ReadFile("images/" + filename + ".pgm")
	util.Check(ioError)

	fields := strings.Fields(string(data))

	if fields[0] != "P5" {
		panic(fmt.Sprintf("[IO] %v %v is not a pgm file", util.Red("ERROR"), filename))
	}

	width, _ := strconv.Atoi(fields[1])
	if width != io.params.ImageWidth {
		panic(fmt.Sprintf("[IO] %v Incorrect pgm width", util.Red("ERROR")))
	}

	height, _ := strconv.Atoi(fields[2])
	if height != io.params.ImageHeight {
		panic(fmt.Sprintf("[IO] %v Incorrect pgm height", util.Red("ERROR")))
	}

	maxval, _ := strconv.Atoi(fields[3])
	if maxval != 255 {
		panic(fmt.Sprintf("[IO] %v Incorrect pgm maxval/bit depth", util.Red("ERROR")))
	}

	image := []byte(fields[4])

	for _, b := range image {
		io.channels.input <- b / 255
	}

	log.Printf("[IO] File %v.pgm input done", filename)
}

// startIo should be the entrypoint of the io goroutine.
func startIo(p Params, c ioChannels) {
	io := ioState{
		params:   p,
		channels: c,
	}

	for command := range io.channels.command {
		// Block and wait for requests from the distributor
		switch command {
		case ioInput:
			io.readPgmImage()
		case ioOutput:
			io.writePgmImage()
		case ioCheckIdle:
			io.channels.idle <- true
		}
	}
}
