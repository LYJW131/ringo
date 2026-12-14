//go:build ignore

// Run "go run verify.go" beside starts.csv. This check is offline.
package main

import (
	"encoding/csv"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
)

const waves = 10

type observation struct {
	track, rate string
	wave        int
}

type block map[string]int // release to milliseconds

func check(ok bool, what string) {
	if !ok {
		panic(what)
	}
}

func number(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		panic(err)
	}
	return n
}

func median(x []int) float64 {
	slices.Sort(x)
	n := len(x)
	return float64(x[(n-1)/2]+x[n/2]) / 2
}

func summary(label string, series map[string][]int, want int) {
	fmt.Println(label, "  n    median ms   p90 ms")
	for _, v := range slices.Sorted(maps.Keys(series)) {
		x := series[v]
		check(len(x) == want, "unexpected sample size for "+v)
		m := median(x)
		fmt.Printf("%-10s %3d %10.1f %8d\n", v, len(x), m, x[(9*len(x)+9)/10-1])
	}
}

// Each draw keeps comparisons paired and preserves the four songs per
// sample rate. A wave is sampled once for all twelve songs, not per song.
func compare(blocks map[observation]block, tracks map[string][]string, a, b string) {
	rates := slices.Sorted(maps.Keys(tracks))
	var diffs []int
	wins := 0
	for _, r := range blocks {
		d := r[a] - r[b]
		diffs = append(diffs, d)
		if d > 0 {
			wins++
		}
	}
	const draws = 20000
	rng := rand.New(rand.NewPCG(20261214, 1))
	var medians [draws]float64
	sample := make([]int, 0, len(blocks))
	for i := range medians {
		var wave [waves]int
		for j := range wave {
			wave[j] = 1 + rng.IntN(waves)
		}
		sample = sample[:0]
		for _, rate := range rates {
			for range 4 {
				track := tracks[rate][rng.IntN(4)]
				for _, w := range wave {
					r := blocks[observation{track, rate, w}]
					sample = append(sample, r[a]-r[b])
				}
			}
		}
		medians[i] = median(sample)
	}
	slices.Sort(medians[:])
	fmt.Printf("%s - %s: median %.1f ms, 95%% [%.1f, %.1f], %d/%d positive\n",
		a, b, median(diffs), medians[draws/40-1], medians[39*draws/40-1], wins, len(diffs))
}

func main() {
	f, err := os.Open("starts.csv")
	if err != nil {
		panic(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		panic(err)
	}
	check(len(rows) == 733, "expected 732 measurements and a header")
	col := map[string]int{}
	for i, name := range rows[0] {
		col[name] = i
	}
	overview, control, expanded := map[string][]int{}, map[string][]int{}, map[string][]int{}
	blocks := map[observation]block{}
	tracks := map[string][]string{}
	for _, row := range rows[1:] {
		get := func(key string) string {
			i, ok := col[key]
			check(ok, "missing field "+key)
			return row[i]
		}
		v, t := get("version"), number(get("pcm_ms"))
		check(get("status") == "ok" && t > 0, "unverified start")
		switch get("batch") {
		case "original":
			overview[v] = append(overview[v], t)
		case "supplement":
			control[v] = append(control[v], t)
			if v == "v1.3.2" {
				overview[v] = append(overview[v], t)
			}
		case "expanded":
			expanded[v] = append(expanded[v], t)
			k := observation{get("track_id"), get("hz"), number(get("wave"))}
			check(k.wave >= 1 && k.wave <= waves, "bad wave")
			if blocks[k] == nil {
				blocks[k] = block{}
			}
			check(blocks[k][v] == 0, "duplicate release in block")
			blocks[k][v] = t
			if !slices.Contains(tracks[k.rate], k.track) {
				tracks[k.rate] = append(tracks[k.rate], k.track)
			}
		default:
			panic("unknown batch")
		}
	}
	check(len(overview) == 9 && len(control) == 3 && len(expanded) == 5, "unexpected release count")
	check(len(blocks) == 120 && len(tracks) == 3, "incomplete design")
	for _, rate := range []string{"44100", "48000", "96000"} {
		check(len(tracks[rate]) == 4, "missing tracks at "+rate)
		slices.Sort(tracks[rate])
	}
	for _, r := range blocks {
		for _, v := range []string{"v0.3.11", "v1.0.0", "v1.2.0", "v1.3.1", "v1.3.2"} {
			check(r[v] > 0, "incomplete block for "+v)
		}
	}
	summary("Overview", overview, 12)
	summary("Concurrent controls", control, 12)
	summary("Expanded", expanded, 120)
	compare(blocks, tracks, "v1.3.1", "v1.3.2")
	compare(blocks, tracks, "v1.0.0", "v0.3.11")
	compare(blocks, tracks, "v1.2.0", "v1.0.0")
	compare(blocks, tracks, "v0.3.11", "v1.3.2")
}
