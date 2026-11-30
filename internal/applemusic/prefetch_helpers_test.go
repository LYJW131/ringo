package applemusic

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"ringo/internal/music"
)

// recorder keeps what the source asked, by when, on the simulated clock.
type recorder struct {
	mu    sync.Mutex
	asked []asked
}

type asked struct {
	url string
	at  time.Time
}

func (r *recorder) note(u string, at time.Time) {
	r.mu.Lock()
	r.asked = append(r.asked, asked{u, at})
	r.mu.Unlock()
}

func (r *recorder) clear() {
	r.mu.Lock()
	r.asked = nil
	r.mu.Unlock()
}

func (r *recorder) all() []asked {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]asked(nil), r.asked...)
}

var toWrapperPath = regexp.MustCompile(`/s/(wake|prepare|find)\b`)

// toWrapper is what reached the wrapper: playlist preparation and waking.
func (r *recorder) toWrapper() []asked {
	var out []asked
	for _, a := range r.all() {
		if toWrapperPath.MatchString(a.url) {
			out = append(out, a)
		}
	}
	return out
}

type preparedSong struct {
	id    string
	ahead bool
	at    time.Time
}

var preparePath = regexp.MustCompile(`/s/prepare/(\d+)`)

func (r *recorder) prepared() []preparedSong {
	var out []preparedSong
	for _, a := range r.all() {
		if m := preparePath.FindStringSubmatch(a.url); m != nil {
			out = append(out, preparedSong{m[1], strings.Contains(a.url, "ahead=1"), a.at})
		}
	}
	return out
}

func tracksOf(ids []string) []music.Track {
	out := make([]music.Track, len(ids))
	for i, id := range ids {
		out[i] = music.Track{ID: id, Name: id}
	}
	return out
}

func idRange(from, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = strconv.Itoa(from + i)
	}
	return out
}
