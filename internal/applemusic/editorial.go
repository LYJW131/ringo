package applemusic

import (
	"context"
	"strings"

	ambrowse "github.com/SyngUp/amcore-hiro-go/ampapi/browse"

	"ringo/internal/i18n"
	"ringo/internal/music"
)

// The editors' pages: New, Radio, a genre's, a See All, a feature of many
// rooms and a curator's, delegated to ampapi/browse.

// groupingPage is New, Radio (by name) or a genre's (by id): the sections of
// its tab.
func (s *Source) groupingPage(name, id string) (*music.Browse, error) {
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	sub := s.subscriber()
	target := orT(id, name)
	p, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().Grouping(ctx, sf, target, ambrowse.EditorialOptions{
			Subscriber:     sub,
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.browsePage(p), nil
}

// room is a See All: all of a row, a page at a time.
func (s *Source) room(id string) (*music.Browse, error) {
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	p, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().Room(ctx, sf, id, ambrowse.EditorialOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	out := s.browsePage(p)
	if p.Next != "" {
		out.Next = "room:" + id + "|" + p.Next
	}
	for _, sec := range out.Sections {
		s.listed(songItems(sec.Items), nil)
	}
	return out, nil
}

// roomNext fetches the next page of an editorial room.
func (s *Source) roomNext(prefix, next string) (*music.Browse, error) {
	lang := s.language()
	p, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().RoomNext(ctx, next, ambrowse.EditorialOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	out := s.browsePage(p)
	if p.Next != "" {
		out.Next = prefix + "|" + p.Next
	}
	for _, sec := range out.Sections {
		s.listed(songItems(sec.Items), nil)
	}
	return out, nil
}

// more is the next part of a list, at next, for the page prefix: a section
// that goes on from the last one's.
func (s *Source) more(prefix, next string, base params) (*music.Browse, error) {
	if !strings.HasPrefix(next, "/v1/me") {
		base = s.mapped(base)
	}
	b, err := s.follow(next, base)
	if err != nil {
		return nil, err
	}
	items := s.items(b, b.Data)
	out := &music.Browse{Sections: []music.Section{{Style: gridStyle(items), Items: items}}}
	if b.Next != "" {
		out.Next = prefix + "|" + b.Next
	}
	s.listed(songItems(items), nil)
	return out, nil
}

// multiroom is a feature: rooms and words under a picture of its own.
func (s *Source) multiroom(id string) (*music.Browse, error) {
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	p, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().MultiRoom(ctx, sf, id, ambrowse.EditorialOptions{
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.browsePage(p), nil
}

// curator is a curator's or a show's page: the editors' page Apple keeps of
// it, if there's one, and else its playlists.
func (s *Source) curator(id string) (*music.Browse, error) {
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	sub := s.subscriber()
	p, err := callBrowse(s, func(ctx context.Context, tok string) (*ambrowse.Page, error) {
		return s.browseClient().Curator(ctx, sf, id, ambrowse.EditorialOptions{
			Subscriber:     sub,
			Language:       lang,
			MediaUserToken: tok,
		})
	})
	if err != nil {
		return nil, err
	}
	out := s.browsePage(p)
	if len(out.Sections) == 1 && out.Sections[0].Title == "Playlists" && out.Sections[0].Style == music.ShelfGrid {
		out.Sections[0].Title = i18n.T("Playlists")
	}
	return out, nil
}
