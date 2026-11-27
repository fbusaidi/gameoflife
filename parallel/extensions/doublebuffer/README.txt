Workers write each generation into a second world buffer. After all workers finish, the distributor swaps the two buffers and reuses them for the next turn.

Extract parallel.zip to a fresh directory for this variant. Copy this variant's gol directory over the extracted gol directory, replacing matching files. From the directory containing go.mod run go build ./... and go test ./... . To run the simulation use go run .
