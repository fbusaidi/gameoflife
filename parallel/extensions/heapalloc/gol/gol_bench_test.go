package gol

import (
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	benchSizesFlag = flag.String(
		"golbench.sizes",
		"64,128,256,512,1024,2048,4096",
		"Comma-separated world sizes",
	)

	benchTurnsFlag = flag.String(
		"golbench.turns",
		"1,10,100,1000",
		"Comma-separated turn counts",
	)

	benchThreadsFlag = flag.String(
		"golbench.threads",
		"auto",
		"Comma-separated thread counts, or auto for powers of two up to GOMAXPROCS",
	)

	benchWarmupFlag = flag.Int(
		"golbench.warmup",
		3,
		"Number of unmeasured warmup runs per configuration",
	)

	benchSeedFlag = flag.Int64(
		"golbench.seed",
		42,
		"Random seed used to generate the initial world",
	)
)

var benchSamplesFlag = flag.String("golbench.samples", "", "Optional CSV path for raw measured latency samples")

type benchResult struct {
	Size    int
	Turns   int
	Threads int
	Samples int
	Warmups int

	TotalMeanMS float64
	TotalStdMS  float64
	TotalP50MS  float64
	TotalP95MS  float64
	TotalP99MS  float64

	TurnMeanUS float64
	TurnStdUS  float64
	TurnP50US  float64
	TurnP95US  float64
	TurnP99US  float64
}

type benchmarkStats struct {
	mean float64
	std  float64
	p50  float64
	p95  float64
	p99  float64
}

type eventDrain struct {
	events chan Event
	done   chan struct{}
	once   sync.Once
}

// BenchmarkGOL times only calculateNextWorldParallel (no IO, no Run).
// Each b.N iteration is one sample, so set the sample count with -benchtime=20x.
func BenchmarkGOL(b *testing.B) {
	sizes, err := parsePositiveIntList(*benchSizesFlag)
	if err != nil {
		b.Fatalf("invalid -golbench.sizes: %v", err)
	}

	turnCounts, err := parsePositiveIntList(*benchTurnsFlag)
	if err != nil {
		b.Fatalf("invalid -golbench.turns: %v", err)
	}

	threadCounts, err := parseThreadCounts(*benchThreadsFlag)
	if err != nil {
		b.Fatalf("invalid -golbench.threads: %v", err)
	}

	if *benchWarmupFlag < 0 {
		b.Fatal("-golbench.warmup cannot be negative")
	}

	// keyed by config: the framework reruns each sub-benchmark (N=1 first,
	// then the real N), and only the last run should be kept.
	results := make(map[[3]int]benchResult)

	for _, size := range sizes {
		initialWorld := generateBenchmarkWorld(
			size,
			size,
			*benchSeedFlag+int64(size),
		)

		for _, turns := range turnCounts {
			for _, threads := range threadCounts {
				name := fmt.Sprintf(
					"size=%d/turns=%d/threads=%d",
					size,
					turns,
					threads,
				)

				b.Run(name, func(b *testing.B) {
					defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(threads))

					drain := newEventDrain()
					defer drain.Close()

					for range *benchWarmupFlag {
						world := cloneBenchmarkWorld(initialWorld)

						for turn := range turns {
							nextWorld := make([][]uint8, size)
							calculateNextWorldParallel(
								world,
								nextWorld,
								size,
								size,
								threads,
								drain.events,
								turn+1,
							)
							world, nextWorld = nextWorld, world
						}

						runtime.KeepAlive(world)
					}

					runtime.GC()

					totalSamplesMS := make([]float64, 0, b.N)
					turnSamplesUS := make([]float64, 0, b.N*turns)

					b.ReportAllocs()
					b.ResetTimer()

					for range b.N {
						b.StopTimer()
						world := cloneBenchmarkWorld(initialWorld)

						b.StartTimer()

						var total time.Duration

						for turn := range turns {
							start := time.Now()
							nextWorld := make([][]uint8, size)

							calculateNextWorldParallel(
								world,
								nextWorld,
								size,
								size,
								threads,
								drain.events,
								turn+1,
							)
							world, nextWorld = nextWorld, world

							elapsed := time.Since(start)
							total += elapsed
							turnSamplesUS = append(
								turnSamplesUS,
								float64(elapsed.Nanoseconds())/1e3,
							)
						}

						totalSamplesMS = append(
							totalSamplesMS,
							float64(total.Nanoseconds())/1e6,
						)

						runtime.KeepAlive(world)
					}

					b.StopTimer()

					writePackagedSamples(b, totalSamplesMS, turnSamplesUS, turns)
					totalStats := computeBenchmarkStats(totalSamplesMS)
					turnStats := computeBenchmarkStats(turnSamplesUS)

					results[[3]int{size, turns, threads}] = benchResult{
						Size:    size,
						Turns:   turns,
						Threads: threads,
						Samples: b.N,
						Warmups: *benchWarmupFlag,

						TotalMeanMS: totalStats.mean,
						TotalStdMS:  totalStats.std,
						TotalP50MS:  totalStats.p50,
						TotalP95MS:  totalStats.p95,
						TotalP99MS:  totalStats.p99,

						TurnMeanUS: turnStats.mean,
						TurnStdUS:  turnStats.std,
						TurnP50US:  turnStats.p50,
						TurnP95US:  turnStats.p95,
						TurnP99US:  turnStats.p99,
					}

					b.ReportMetric(totalStats.mean, "total_mean_ms")
					b.ReportMetric(totalStats.std, "total_std_ms")
					b.ReportMetric(totalStats.p50, "total_p50_ms")
					b.ReportMetric(totalStats.p95, "total_p95_ms")
					b.ReportMetric(totalStats.p99, "total_p99_ms")

					b.ReportMetric(turnStats.mean, "turn_mean_us")
					b.ReportMetric(turnStats.std, "turn_std_us")
					b.ReportMetric(turnStats.p50, "turn_p50_us")
					b.ReportMetric(turnStats.p95, "turn_p95_us")
					b.ReportMetric(turnStats.p99, "turn_p99_us")
				})
			}
		}
	}

	b.Cleanup(func() {
		sorted := make([]benchResult, 0, len(results))
		for _, result := range results {
			sorted = append(sorted, result)
		}

		sort.Slice(sorted, func(i, j int) bool {
			if sorted[i].Size != sorted[j].Size {
				return sorted[i].Size < sorted[j].Size
			}

			if sorted[i].Turns != sorted[j].Turns {
				return sorted[i].Turns < sorted[j].Turns
			}

			return sorted[i].Threads < sorted[j].Threads
		})

		fmt.Println()
		fmt.Println(
			"size,turns,threads,samples,warmups," +
				"total_mean_ms,total_std_ms,total_p50_ms,total_p95_ms,total_p99_ms," +
				"turn_mean_us,turn_std_us,turn_p50_us,turn_p95_us,turn_p99_us",
		)

		for _, result := range sorted {
			fmt.Printf(
				"%d,%d,%d,%d,%d,"+
					"%.6f,%.6f,%.6f,%.6f,%.6f,"+
					"%.6f,%.6f,%.6f,%.6f,%.6f\n",
				result.Size,
				result.Turns,
				result.Threads,
				result.Samples,
				result.Warmups,

				result.TotalMeanMS,
				result.TotalStdMS,
				result.TotalP50MS,
				result.TotalP95MS,
				result.TotalP99MS,

				result.TurnMeanUS,
				result.TurnStdUS,
				result.TurnP50US,
				result.TurnP95US,
				result.TurnP99US,
			)
		}
	})
}

var chdirRoot sync.Once

// BenchmarkFullGOL times whole gol.Run calls, including reading images/NxN.pgm
// and writing out/NxNxT.pgm. Sizes without an input image are skipped.
// Each b.N iteration is one sample, so set the sample count with -benchtime=20x.
func BenchmarkFullGOL(b *testing.B) {
	// Run uses paths relative to the repo root; go test runs in gol/.
	chdirRoot.Do(func() {
		if err := os.Chdir(".."); err != nil {
			b.Fatal(err)
		}
	})
	log.SetOutput(io.Discard) // silence "[IO] ... done" logs

	sizes, err := parsePositiveIntList(*benchSizesFlag)
	if err != nil {
		b.Fatalf("invalid -golbench.sizes: %v", err)
	}
	turnCounts, err := parsePositiveIntList(*benchTurnsFlag)
	if err != nil {
		b.Fatalf("invalid -golbench.turns: %v", err)
	}
	threadCounts, err := parseThreadCounts(*benchThreadsFlag)
	if err != nil {
		b.Fatalf("invalid -golbench.threads: %v", err)
	}

	runOnce := func(p Params) {
		events := make(chan Event, 1000)
		go Run(p, events, nil)
		for range events { // Run closes events when finished
		}
	}

	for _, size := range sizes {
		for _, turns := range turnCounts {
			for _, threads := range threadCounts {
				name := fmt.Sprintf("size=%d/turns=%d/threads=%d", size, turns, threads)
				b.Run(name, func(b *testing.B) {
					if _, err := os.Stat(fmt.Sprintf("images/%dx%d.pgm", size, size)); err != nil {
						b.Skipf("no input image for %dx%d", size, size)
					}
					defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(threads))
					p := Params{Turns: turns, Threads: threads, ImageWidth: size, ImageHeight: size}

					for range *benchWarmupFlag {
						runOnce(p)
					}
					runtime.GC()

					samplesMS := make([]float64, 0, b.N)
					b.ReportAllocs()
					b.ResetTimer()
					for range b.N {
						start := time.Now()
						runOnce(p)
						samplesMS = append(samplesMS, float64(time.Since(start).Nanoseconds())/1e6)
					}
					b.StopTimer()

					writePackagedSamples(b, samplesMS, nil, turns)
					stats := computeBenchmarkStats(samplesMS)
					b.ReportMetric(stats.mean, "full_mean_ms")
					b.ReportMetric(stats.std, "full_std_ms")
					b.ReportMetric(stats.p50, "full_p50_ms")
					b.ReportMetric(stats.p95, "full_p95_ms")
					b.ReportMetric(stats.p99, "full_p99_ms")
				})
			}
		}
	}
}

func newEventDrain() *eventDrain {
	drain := &eventDrain{
		events: make(chan Event, 4096),
		done:   make(chan struct{}),
	}

	go func() {
		for range drain.events {
		}

		close(drain.done)
	}()

	return drain
}

func (d *eventDrain) Close() {
	d.once.Do(func() {
		close(d.events)
		<-d.done
	})
}

func generateBenchmarkWorld(width, height int, seed int64) [][]uint8 {
	rng := rand.New(rand.NewSource(seed))
	world := makeWorld(width, height)

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if rng.Intn(4) == 0 {
				world[y][x] = 1
			}
		}
	}

	return world
}

func cloneBenchmarkWorld(source [][]uint8) [][]uint8 {
	if len(source) == 0 {
		return nil
	}

	height := len(source)
	width := len(source[0])
	destination := makeWorld(width, height)

	for y := 0; y < height; y++ {
		copy(destination[y], source[y])
	}

	return destination
}

func computeBenchmarkStats(samples []float64) benchmarkStats {
	if len(samples) == 0 {
		return benchmarkStats{}
	}

	sortedSamples := append([]float64(nil), samples...)
	sort.Float64s(sortedSamples)

	var sum float64

	for _, sample := range sortedSamples {
		sum += sample
	}

	mean := sum / float64(len(sortedSamples))

	var squaredDifferenceSum float64

	for _, sample := range sortedSamples {
		difference := sample - mean
		squaredDifferenceSum += difference * difference
	}

	variance := squaredDifferenceSum / float64(len(sortedSamples))

	return benchmarkStats{
		mean: mean,
		std:  math.Sqrt(variance),
		p50:  benchmarkPercentile(sortedSamples, 50),
		p95:  benchmarkPercentile(sortedSamples, 95),
		p99:  benchmarkPercentile(sortedSamples, 99),
	}
}

func benchmarkPercentile(sortedSamples []float64, percentile float64) float64 {
	if len(sortedSamples) == 0 {
		return 0
	}

	if len(sortedSamples) == 1 {
		return sortedSamples[0]
	}

	position := percentile / 100 * float64(len(sortedSamples)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))

	if lower == upper {
		return sortedSamples[lower]
	}

	weight := position - float64(lower)

	return sortedSamples[lower]*(1-weight) +
		sortedSamples[upper]*weight
}

func parseThreadCounts(value string) ([]int, error) {
	value = strings.TrimSpace(value)

	if strings.EqualFold(value, "auto") {
		maxThreads := runtime.GOMAXPROCS(0)
		threadCounts := make([]int, 0)

		for threads := 1; threads <= maxThreads; threads <<= 1 {
			threadCounts = append(threadCounts, threads)
		}

		if len(threadCounts) == 0 ||
			threadCounts[len(threadCounts)-1] != maxThreads {
			threadCounts = append(threadCounts, maxThreads)
		}

		return threadCounts, nil
	}

	return parsePositiveIntList(value)
}

func parsePositiveIntList(value string) ([]int, error) {
	parts := strings.Split(value, ",")
	values := make([]int, 0, len(parts))
	seen := make(map[int]struct{})

	for _, part := range parts {
		part = strings.TrimSpace(part)

		if part == "" {
			continue
		}

		number, err := strconv.Atoi(part)
		if err != nil {
			return nil, fmt.Errorf("%q is not an integer", part)
		}

		if number < 1 {
			return nil, fmt.Errorf("%d must be greater than zero", number)
		}

		if _, exists := seen[number]; exists {
			continue
		}

		seen[number] = struct{}{}
		values = append(values, number)
	}

	if len(values) == 0 {
		return nil, fmt.Errorf("no values were supplied")
	}

	sort.Ints(values)
	return values, nil
}

// Raw sample export runs after StopTimer. Calibration overwrites this file;
// the final benchmark invocation leaves the requested sample count.
func writePackagedSamples(b *testing.B, totals, turns []float64, count int) {
	if *benchSamplesFlag == "" {
		return
	}
	f, err := os.Create(*benchSamplesFlag)
	if err != nil {
		b.Fatal(err)
	}
	if _, err = fmt.Fprintln(f, "sample,total_ms,turn,turn_us"); err != nil {
		b.Fatal(err)
	}
	for i, total := range totals {
		if len(turns) == 0 {
			_, err = fmt.Fprintf(f, "%d,%.9f,,\n", i+1, total)
		} else {
			for j := 0; j < count; j++ {
				_, err = fmt.Fprintf(f, "%d,%.9f,%d,%.9f\n", i+1, total, j+1, turns[i*count+j])
				if err != nil {
					b.Fatal(err)
				}
			}
		}
		if err != nil {
			b.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
}
