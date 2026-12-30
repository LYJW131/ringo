package applemusic

import (
	"context"
	"strings"

	ambrowse "github.com/SyngUp/amcore-hiro-go/ampapi/browse"
)

// Suggestions of what a search being typed may be after.

func (s *Source) suggest(term string) ([]string, error) {
	s.warm()
	if strings.TrimSpace(term) == "" {
		return []string{}, nil
	}
	sf, err := s.storefront()
	if err != nil {
		return nil, err
	}
	lang := s.language()
	return callBrowse(s, func(ctx context.Context, tok string) ([]string, error) {
		return s.browseClient().SearchSuggestions(ctx, sf, term, ambrowse.SearchOptions{
			Limit:          10,
			Language:       lang,
			MediaUserToken: tok,
		})
	})
}
