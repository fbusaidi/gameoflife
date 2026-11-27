package main

import (
	"flag"
	"log"
	"uk.ac.bris.cs/gameoflife/worker"
)

func main() {
	listen := flag.String("listen", ":8040", "worker listen address")
	flag.Parse()
	if err := worker.Accept(*listen); err != nil {
		log.Fatal(err)
	}
}
