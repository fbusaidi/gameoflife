package main

import (
	"flag"
	"log"
	"strings"
	"uk.ac.bris.cs/gameoflife/engine"
)

func main() {
	listen := flag.String("listen", ":8030", "broker listen address")
	workers := flag.String("workers", "127.0.0.1:8040", "comma-separated worker addresses")
	flag.Parse()

	addresses := make([]string, 0)
	for _, address := range strings.Split(*workers, ",") {
		address = strings.TrimSpace(address)
		if address != "" {
			addresses = append(addresses, address)
		}
	}
	if err := engine.AcceptConn(*listen, addresses); err != nil {
		log.Fatal(err)
	}
}
