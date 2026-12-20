package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// LiteratureItem is intentionally provider-neutral so local references and
// OpenAlex/Crossref-style results can be shown in the same UI.
type LiteratureItem struct {
	Title    string   `json:"title"`
	Authors  []string `json:"authors,omitempty"`
	Year     int      `json:"year,omitempty"`
	URL      string   `json:"url"`
	Abstract string   `json:"abstract,omitempty"`
	Source   string   `json:"source"`
}

type LiteratureSearcher interface {
	Search(context.Context, string, int) ([]LiteratureItem, error)
}

// LocalLiteratureSearcher keeps the agent useful offline and points users to
// authoritative documentation for the algorithms it wraps.
type LocalLiteratureSearcher struct{}

func (LocalLiteratureSearcher) Search(_ context.Context, query string, limit int) ([]LiteratureItem, error) {
	items := []LiteratureItem{
		{Title: "本项目识别码算法说明", URL: "https://github.com/KirisameGerisa/identifying-code-tool", Source: "offline-project-reference"},
		{Title: "Graph theory and network analysis", URL: "https://mathworld.wolfram.com/Graph.html", Source: "local-reference"},
		{Title: "Graph package API and algorithms", URL: "https://pkg.go.dev/github.com/dominikbraun/graph", Source: "project-documentation"},
	}
	if limit <= 0 || limit >= len(items) {
		return items, nil
	}
	return items[:limit], nil
}

// OpenAlexSearcher is an optional live search adapter. Set
// GRAPH_AGENT_SEARCH_URL to an API-compatible endpoint (the default OpenAlex
// endpoint is used by the CLI flag) to enable it; failures can be reported to
// the user without affecting graph generation.
type OpenAlexSearcher struct {
	Endpoint string
	Client   *http.Client
}

func NewOpenAlexSearcher(endpoint string) *OpenAlexSearcher {
	return &OpenAlexSearcher{Endpoint: strings.TrimRight(endpoint, "/"), Client: &http.Client{Timeout: 8 * time.Second}}
}

func (s *OpenAlexSearcher) Search(ctx context.Context, query string, limit int) ([]LiteratureItem, error) {
	if s.Endpoint == "" {
		return nil, fmt.Errorf("literature search endpoint is not configured")
	}
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("query cannot be empty")
	}
	endpoint, err := url.Parse(s.Endpoint)
	if err != nil {
		return nil, err
	}
	params := endpoint.Query()
	params.Set("search", query)
	params.Set("per-page", fmt.Sprint(limit))
	endpoint.RawQuery = params.Encode()
	requestURL := endpoint.String()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("literature search returned HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Results []struct {
			Title       string           `json:"title"`
			Publication int              `json:"publication_year"`
			URL         string           `json:"doi"`
			Abstract    map[string][]int `json:"abstract_inverted_index"`
			Primary     struct {
				LandingPageURL string `json:"landing_page_url"`
			} `json:"primary_location"`
			Authorships []struct {
				Author struct {
					DisplayName string `json:"display_name"`
				} `json:"author"`
			} `json:"authorships"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	items := make([]LiteratureItem, 0, len(payload.Results))
	for _, item := range payload.Results {
		authors := make([]string, 0, len(item.Authorships))
		for _, authorship := range item.Authorships {
			if authorship.Author.DisplayName != "" {
				authors = append(authors, authorship.Author.DisplayName)
			}
		}
		link := item.Primary.LandingPageURL
		if link == "" {
			link = item.URL
		}
		words := make([]string, 0)
		for _, positions := range item.Abstract {
			for _, p := range positions {
				if p >= 0 && p < 3000 && p >= len(words) {
					words = append(words, make([]string, p-len(words)+1)...)
				}
			}
		}
		for word, positions := range item.Abstract {
			for _, p := range positions {
				if p >= 0 && p < len(words) {
					words[p] = word
				}
			}
		}
		items = append(items, LiteratureItem{Title: item.Title, Authors: authors, Year: item.Publication, URL: link, Abstract: strings.Join(words, " "), Source: "openalex"})
	}
	return items, nil
}
