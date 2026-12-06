package applemusic

import (
	"strings"

	amlyrics "github.com/SyngUp/amcore-hiro-go/lyrics"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

// Lyrics: Apple's TTML, word by word where Apple has it, with the
// translation into the listener's language when there is one, and how the
// lines are said, in Latin letters, when they're written in others.

func lyricsLanguage() string {
	if i18n.Language() == i18n.Chinese {
		return "zh-Hans-CN"
	}
	return "en-US"
}

func (s *Source) lyrics(id string) (*music.Lyrics, error) {
	if !isCatalogID(id) || !s.signedIn() {
		return nil, nil
	}
	language := lyricsLanguage()
	p := params{"l[lyrics]": language, "extend": "ttmlLocalizations", "l[script]": "en-Latn"}
	for _, kind := range []string{"syllable-lyrics", "lyrics"} {
		b, err := s.catalog("/songs/"+id+"/"+kind, p)
		if err != nil || len(b.Data) == 0 || b.Data[0] == nil {
			continue
		}
		a := b.Data[0].attrs()
		ttml := orT(a.TTMLLocalizations, a.TTML)
		if ttml != "" {
			return parseTTML(ttml, strings.Split(language, "-")[0]), nil
		}
	}
	return nil, nil
}

// parseTTML is TTML's lines, with the translation into language (zh, en)
// where there is one, and their pronunciation where Apple sends it: asked
// for a script (l[script]), it does for lines written in another.
func parseTTML(ttml, language string) *music.Lyrics {
	doc, err := amlyrics.ParseTTML(ttml)
	if err != nil || doc == nil {
		return nil
	}
	resolved := amlyrics.ResolveLines(doc, language)
	if len(resolved) == 0 {
		return nil
	}
	var translit map[string]amlyrics.LocalizedLine
	if len(doc.Transliterations) > 0 {
		translit = doc.Transliterations[0].Lines
	}
	lines := make([]music.LyricLine, 0, len(resolved))
	for _, rl := range resolved {
		line := music.LyricLine{
			Start:         rl.At.Milliseconds(),
			End:           rl.End.Milliseconds(),
			Text:          rl.Text,
			Translation:   rl.Translation,
			Pronunciation: rl.Pronunciation,
			Other:         rl.Other,
			Background:    toLyricWords(rl.Behind),
		}
		// Keep Words empty when the source gave only line-level timing so
		// internal/lyrics.FromSource distinguishes source-timed words (Sung).
		if rl.Sung {
			line.Words = toLyricWords(rl.Words)
		}
		if rl.Key != "" && len(translit[rl.Key].Words) > 0 {
			line.Pronounced = toLyricWords(rl.Pronounced)
		}
		lines = append(lines, line)
	}
	return &music.Lyrics{Lines: lines}
}

func toLyricWords(words []amlyrics.Word) []music.LyricWord {
	if len(words) == 0 {
		return nil
	}
	out := make([]music.LyricWord, len(words))
	for i, w := range words {
		out[i] = music.LyricWord{
			Start: w.Start.Milliseconds(),
			End:   w.End.Milliseconds(),
			Text:  w.Text,
		}
	}
	return out
}
