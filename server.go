package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

//go:embed templates
var templateFiles embed.FS

// Server answers searches and serves the web pages.
type Server struct {
	cfg    Config
	store  *Store
	pages  map[string]*template.Template
	client *http.Client
}

func NewServer(cfg Config, store *Store) *Server {
	s := &Server{
		cfg:    cfg,
		store:  store,
		pages:  map[string]*template.Template{},
		client: &http.Client{Timeout: 5 * time.Second},
	}
	for _, name := range []string{"index", "help", "list"} {
		s.pages[name] = template.Must(template.ParseFS(templateFiles, "templates/base.html", "templates/"+name+".html"))
	}
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.search)
	mux.HandleFunc("POST /{$}", s.search)
	mux.HandleFunc("GET /help", func(w http.ResponseWriter, _ *http.Request) { s.render(w, "help") })
	mux.HandleFunc("GET /list", func(w http.ResponseWriter, _ *http.Request) { s.render(w, "list") })
	mux.HandleFunc("GET /opensearch.xml", s.openSearch)
	mux.HandleFunc("GET /suggest", s.suggest)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _ = writeText(w, "ok") })

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// form-action is left out on purpose: browsers would apply it to the
		// redirect that follows a search, and block it.
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.FormValue("q"))
	words := strings.Fields(query)
	if len(words) == 0 {
		s.render(w, "index")
		return
	}
	// Links can change, so browsers must not remember where one went.
	w.Header().Set("Cache-Control", "no-store")

	name, args := words[0], words[1:]
	if c, ok := findCommand(name); ok {
		if c.changes && s.fromOtherSite(r) {
			http.Error(w, "Links can't be changed from another website.", http.StatusForbidden)
			return
		}
		if err := c.run(s, w, r, args); err != nil {
			status := http.StatusBadRequest
			if errors.As(err, new(saveError)) {
				log.Printf("%s: %v", c.Name, err)
				status = http.StatusInternalServerError
			}
			http.Error(w, fmt.Sprintf("%s: %v", c.Name, err), status)
		}
		return
	}
	if link, ok := s.store.Get(name); ok {
		http.Redirect(w, r, expand(link, strings.Join(args, " ")), http.StatusFound)
		return
	}
	if s.cfg.SearchURL == "" {
		http.Error(w, fmt.Sprintf("There is no link called %q.", name), http.StatusNotFound)
		return
	}
	http.Redirect(w, r, expand(s.cfg.SearchURL, query), http.StatusFound)
}

// fromOtherSite reports whether another website caused this request. Commands
// arrive as plain GET requests from the address bar and there is no login, so
// without this any page could change links just by loading an image.
func (s *Server) fromOtherSite(r *http.Request) bool {
	// Browsers send this only over HTTPS or to localhost.
	switch r.Header.Get("Sec-Fetch-Site") {
	case "none", "same-origin":
		return false
	case "cross-site", "same-site":
		return true
	}
	source := r.Header.Get("Origin")
	if source == "" {
		source = r.Header.Get("Referer")
	}
	if source == "" {
		return false
	}
	u, err := url.Parse(source)
	if err != nil || u.Host == "" {
		return true
	}
	base, _ := url.Parse(s.cfg.BaseURL)
	return !strings.EqualFold(u.Host, r.Host) && !strings.EqualFold(u.Host, base.Host)
}

func (s *Server) render(w http.ResponseWriter, name string) {
	var buf bytes.Buffer
	err := s.pages[name].ExecuteTemplate(&buf, "base", map[string]any{
		"Title":    s.cfg.Title,
		"BaseURL":  s.cfg.BaseURL,
		"Links":    s.store.List(),
		"Commands": commands,
	})
	if err != nil {
		log.Printf("rendering %s: %v", name, err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (s *Server) openSearch(w http.ResponseWriter, _ *http.Request) {
	var title, base bytes.Buffer
	_ = xml.EscapeText(&title, []byte(s.cfg.Title))
	_ = xml.EscapeText(&base, []byte(s.cfg.BaseURL))
	w.Header().Set("Content-Type", "application/opensearchdescription+xml; charset=utf-8")
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/">
  <ShortName>%[1]s</ShortName>
  <Description>Golinks smart bookmarks</Description>
  <Tags>search</Tags>
  <Url type="text/html" method="get" template="%[2]s/?q={searchTerms}"/>
  <Url type="application/x-suggestions+json" method="get" template="%[2]s/suggest?q={searchTerms}"/>
</OpenSearchDescription>
`, title.String(), base.String())
}

// suggest relays search suggestions. If they can't be fetched it returns none,
// since the browser asks again on every key press.
func (s *Server) suggest(w http.ResponseWriter, r *http.Request) {
	query := r.FormValue("q")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	body, err := s.fetchSuggestions(r, query)
	if err != nil {
		log.Printf("suggestions: %v", err)
	}
	if body == nil {
		body, _ = json.Marshal([]any{query, []string{}})
	}
	_, _ = w.Write(body)
}

func (s *Server) fetchSuggestions(r *http.Request, query string) ([]byte, error) {
	if s.cfg.SuggestURL == "" || query == "" {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, expand(s.cfg.SuggestURL, query), nil)
	if err != nil {
		return nil, errors.New("invalid suggestURL")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		// The full error would put what was typed in the log.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream returned %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}
