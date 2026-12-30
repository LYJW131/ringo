package applemusic

import (
	"context"

	ambrowse "github.com/SyngUp/amcore-hiro-go/ampapi/browse"
	"github.com/SyngUp/amcore-hiro-go/amsdk"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

// The catalog's pages made of lists: charts, search, and search landing,
// delegated to ampapi/browse.

// group / groups remain only for following Apple's raw search-more next cursor URLs.
type group struct {
	Name string      `json:"name"`
	Next string      `json:"next"`
	Data []*resource `json:"data"`
}

type groups[G any] struct {
	Results   map[string]G                    `json:"results"`
	Resources map[string]map[string]*resource `json:"resources"`
}

func (g *groups[G]) body() *body { return &body{Resources: g.Resources} }

// charts is the charts of all music, or of a genre: a section a chart, in
// Apple's order. A city's and the world's daily charts are playlists.
func (s *Source) charts(genre string) (*music.Browse, error) {
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	p, err := withMusicData(s, sf, func(data *amsdk.Data) (*ambrowse.Page, error) {
		return data.Catalog().Charts(s.ctx, ambrowse.ChartsOptions{Genre: genre, Language: lang})
	})
	if err != nil {
		return nil, err
	}
	out := s.browsePage(p)
	out.Title = i18n.T("Charts")
	for _, sec := range out.Sections {
		if sec.Style == music.ShelfTracks {
			s.listed(songItems(sec.Items), nil)
		}
	}
	return out, nil
}

// chart is a chart whole, or its next part: path is Apple's.
func (s *Source) chart(path string) (*music.Browse, error) {
	lang := s.language()
	p, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().ChartPage(ctx, path, ambrowse.ChartsOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	out := s.browsePage(p)
	if p.Next != "" {
		out.Next = "chart|" + p.Next
	}
	for _, sec := range out.Sections {
		s.listed(songItems(sec.Items), nil)
	}
	return out, nil
}

// searchParams are preserved solely for continuing Apple's raw search-more next cursor URLs.
func searchParams(term string) params {
	return params{
		"term":                  term,
		"limit":                 "21",
		"types":                 "activities,albums,apple-curators,artists,curators,editorial-items,music-movies,music-videos,playlists,record-labels,songs,stations,tv-episodes,uploaded-videos",
		"extend":                "artistUrl",
		"with":                  "serverBubbles",
		"art[url]":              "f",
		"art[music-videos:url]": "c",
		"relate[albums]":        "artists",
		"relate[songs]":         "albums",
		"include[albums]":       "artists",
		"include[music-videos]": "artists",
		"include[stations]":     "radio-show",
		"include[songs]":        "artists",
		"fields[artists]":       "url,name,artwork",
		"omit[resource]":        "autos",
		"platform":              "web",
		"format[resources]":     "map",
	}
}

// searchPage is all a search finds: the top results, of every kind, then a
// section a kind, each with the rest a page of its own.
func (s *Source) searchPage(term string) (*music.Browse, error) {
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	res, err := withMusicData(s, sf, func(data *amsdk.Data) (ambrowse.SearchResult, error) {
		return data.Catalog().Search(s.ctx, term, ambrowse.SearchOptions{
			ServerBubbles: true,
			Limit:         21,
			Language:      lang,
		})
	})
	if err != nil {
		return nil, err
	}
	out := &music.Browse{Title: term}
	for _, g := range res.Groups {
		items := s.browseItems(g.Items)
		if len(items) == 0 {
			continue
		}
		style := string(g.Style)
		if style == "" {
			style = shelfStyle(items)
		}
		if style == music.ShelfTracks {
			s.listed(songItems(items), nil)
		}
		sec := music.Section{Title: g.Name, Style: style, Items: items}
		if g.Next != "" {
			sec.MorePage = "search-more:" + g.Key + ":" + term
		}
		out.Sections = append(out.Sections, sec)
	}
	return out, nil
}

// searchMore is all a search found of one kind (key, as Apple groups them),
// or, with next, its next part.
func (s *Source) searchMore(key, term, next string) (*music.Browse, error) {
	if next == "" {
		sf, err := s.storefront()
		if err != nil {
			return nil, err
		}
		lang := s.language()
		res, err := withMusicData(s, sf, func(data *amsdk.Data) (ambrowse.SearchResult, error) {
			return data.Catalog().Search(s.ctx, term, ambrowse.SearchOptions{
				ServerBubbles: true,
				Groups:        []string{key},
				Limit:         25,
				Language:      lang,
			})
		})
		if err != nil {
			return nil, err
		}
		out := &music.Browse{Title: term}
		for _, g := range res.Groups {
			if g.Key != key {
				continue
			}
			items := s.browseItems(g.Items)
			out.Title = orT(g.Name, term)
			out.Sections = []music.Section{{Style: gridStyle(items), Items: items}}
			if g.Next != "" {
				out.Next = "search-more:" + key + ":" + term + "|" + g.Next
			}
			s.listed(songItems(items), nil)
			return out, nil
		}
		return out, nil
	}
	p := searchParams(term)
	var g groups[*group]
	if err := s.requestJSON(s.amp+continued(next, s.withLanguage(p)), reqOpts{}, &g); err != nil {
		return nil, err
	}
	out := &music.Browse{Title: term}
	c := g.Results[key]
	if c == nil {
		return out, nil
	}
	items := s.items(g.body(), c.Data)
	out.Title = orT(c.Name, term)
	out.Sections = []music.Section{{Style: gridStyle(items), Items: items}}
	if c.Next != "" {
		out.Next = "search-more:" + key + ":" + term + "|" + c.Next
	}
	s.listed(songItems(items), nil)
	return out, nil
}

// searchLanding is what Search shows before a word is typed: the
// categories to browse.
func (s *Source) searchLanding() (*music.Browse, error) {
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	p, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().SearchLanding(ctx, sf, ambrowse.SearchOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	out := s.browsePage(p)
	out.Title = i18n.T("Search")
	return out, nil
}
