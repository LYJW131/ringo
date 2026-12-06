package lyrics

import (
	"sort"
	"strings"
	"time"

	amlyrics "github.com/SyngUp/amcore-hiro-go/lyrics"

	"ringo/internal/music"
)

// A Line is a line of timed lyrics, with its translation and how it is
// said, if any, and when each of its words is sung.
type Line = amlyrics.ResolvedLine

// A Word is a word of a line, or a character of Chinese or Japanese,
// with when it is sung.
type Word = amlyrics.Word

// FromSource makes the lines to show from what a source answers: its timed
// lines, each word with its time or, where it has none, sharing the line's.
func FromSource(l *music.Lyrics) []Line {
	if l == nil {
		return nil
	}
	ms := func(n int64) time.Duration { return time.Duration(n) * time.Millisecond }
	out := make([]Line, 0, len(l.Lines))
	for _, sl := range l.Lines {
		line := Line{
			At:            ms(sl.Start),
			End:           ms(sl.End),
			Text:          strings.TrimSpace(sl.Text),
			Translation:   sl.Translation,
			Other:         sl.Other,
			Pronunciation: strings.TrimSpace(sl.Pronunciation),
		}
		for _, w := range sl.Pronounced {
			line.Pronounced = append(line.Pronounced, Word{Text: w.Text, Start: ms(w.Start), End: ms(w.End)})
		}
		for _, w := range sl.Words {
			line.Words = append(line.Words, Word{Text: w.Text, Start: ms(w.Start), End: ms(w.End)})
		}
		line.Sung = len(line.Words) > 0
		for _, w := range sl.Background {
			line.Behind = append(line.Behind, Word{Text: w.Text, Start: ms(w.Start), End: ms(w.End)})
		}
		if line.Text == "" {
			for _, w := range sl.Words {
				line.Text += w.Text
			}
			line.Text = strings.TrimSpace(line.Text)
		}
		if line.Text == "" {
			continue
		}
		out = append(out, line)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	// A line without an end lasts until the next; one without words shares
	// its time among them.
	for i := range out {
		l := &out[i]
		if l.End <= l.At {
			l.End = l.At + 6*time.Second
			if i+1 < len(out) {
				l.End = min(l.End, out[i+1].At)
			}
		}
		if len(l.Words) == 0 {
			l.Words = SpreadWords(l.Text, l.At, l.End)
		}
		if len(l.Pronounced) == 0 {
			l.Pronounced = SpreadWords(l.Pronunciation, l.At, l.End)
		}
	}
	return out
}

// SpreadWords splits text into words, each Chinese, Japanese or Korean
// character one of them, and shares the time from start to end among them
// by their lengths, for lines whose words have no times of their own.
func SpreadWords(text string, start, end time.Duration) []Word {
	return amlyrics.SpreadWords(text, start, end)
}

// Lang answers "ja" for lyrics in Japanese, any of whose lines has kana,
// and "" for any others, which take the app's language.
func Lang(lines []Line) string {
	return amlyrics.DetectLanguage(lines)
}

// Still reports whether lines have no times: lyrics a source has as words
// alone, every line at the song's start. There is no line of them being
// sung, and none to follow.
func Still(lines []Line) bool {
	return amlyrics.IsStill(lines)
}

// Index returns the line sung at pos, or -1 before the first.
func Index(lines []Line, pos time.Duration) int {
	return amlyrics.IndexAt(lines, pos)
}
