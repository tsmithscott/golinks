package main

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

//go:embed templates static
var files embed.FS

// Server answers searches and serves the web pages.
type Server struct {
	cfg    Config
	store  *Store
	pages  map[string]*template.Template
	assets string // changes whenever a static file does
	client *http.Client
}

func NewServer(cfg Config, store *Store) *Server {
	s := &Server{
		cfg:    cfg,
		store:  store,
		pages:  map[string]*template.Template{},
		client: &http.Client{Timeout: 5 * time.Second},
	}
	for _, name := range []string{"index", "help"} {
		s.pages[name] = template.Must(template.ParseFS(files, "templates/base.html", "templates/"+name+".html"))
	}
	s.assets = hashAssets()
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.search)
	mux.HandleFunc("POST /{$}", s.search)
	mux.HandleFunc("GET /help", func(w http.ResponseWriter, r *http.Request) { s.render(w, r, "help") })
	mux.HandleFunc("GET /list", func(w http.ResponseWriter, r *http.Request) { s.render(w, r, "index") })
	mux.HandleFunc("POST /api/links", s.changeLinks)
	mux.Handle("GET /static/", cacheAssets(http.FileServerFS(files)))
	mux.HandleFunc("GET /opensearch.xml", s.openSearch)
	mux.HandleFunc("GET /suggest", s.suggest)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _ = writeText(w, "ok") })

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// form-action is left out on purpose: browsers would apply it to the
		// redirect that follows a search, and block it.
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		mux.ServeHTTP(w, r)
	})
}

const otherSiteMessage = "Links can't be changed from another website. If this is your golinks page, set BASEURL to the address you opened."

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.FormValue("q"))
	words := strings.Fields(query)
	if len(words) == 0 {
		s.render(w, r, "index")
		return
	}
	// Links can change, so browsers must not remember where one went.
	w.Header().Set("Cache-Control", "no-store")

	name, args := words[0], words[1:]
	if c, ok := findCommand(name); ok {
		if c.changes && s.fromOtherSite(r) {
			http.Error(w, otherSiteMessage, http.StatusForbidden)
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

// baseURL returns the address the browser used, without a trailing slash. Unless
// BASEURL sets it, it comes from the request and the headers that reverse
// proxies add. Another website can't make a browser send those headers.
func (s *Server) baseURL(r *http.Request) string {
	if s.cfg.BaseURL != "" {
		return s.cfg.BaseURL
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(firstValue(r, "X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	if forwarded := firstValue(r, "X-Forwarded-Host"); forwarded != "" {
		if u, err := url.Parse(scheme + "://" + forwarded); err == nil && u.Host == forwarded {
			return scheme + "://" + forwarded
		}
	}
	return scheme + "://" + r.Host
}

// firstValue returns the part of a header set by the proxy nearest the browser.
func firstValue(r *http.Request, header string) string {
	value, _, _ := strings.Cut(r.Header.Get(header), ",")
	return strings.TrimSpace(value)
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
	if strings.EqualFold(u.Host, r.Host) {
		return false
	}
	base, err := url.Parse(s.baseURL(r))
	return err != nil || !strings.EqualFold(u.Host, base.Host)
}

// changeLinks saves several additions and removals as one change, and replies
// with every link. Requiring JSON means a browser won't send this from another
// site without asking first, which this server never allows.
func (s *Server) changeLinks(w http.ResponseWriter, r *http.Request) {
	if s.fromOtherSite(r) {
		http.Error(w, otherSiteMessage, http.StatusForbidden)
		return
	}
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/json" {
		http.Error(w, "Send JSON.", http.StatusUnsupportedMediaType)
		return
	}
	var change struct {
		Set    map[string]string `json:"set"`
		Remove []string          `json:"remove"`
		// Undo puts back links as they were, including imported ones that
		// would not be accepted as new.
		Restore bool `json:"restore"`
	}
	if err := json.NewDecoder(r.Body).Decode(&change); err != nil {
		http.Error(w, "Send valid JSON.", http.StatusBadRequest)
		return
	}
	for name, link := range change.Set {
		err := validateLink(name, link)
		if change.Restore && name != "" && link != "" {
			err = nil
		}
		if err != nil {
			http.Error(w, sentence(err.Error()), http.StatusBadRequest)
			return
		}
	}
	if err := s.store.Change(change.Set, change.Remove); err != nil {
		log.Printf("saving links: %v", err)
		http.Error(w, "Couldn't save the links. See the server's log.", http.StatusInternalServerError)
		return
	}
	all := map[string]string{}
	for _, l := range s.store.List() {
		all[l.Name] = l.URL
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(all)
}

func sentence(s string) string {
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

func hashAssets() string {
	h := sha256.New()
	err := fs.WalkDir(files, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := files.ReadFile(path)
		h.Write(content)
		return err
	})
	if err != nil {
		panic(err) // the files are compiled in
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

func cacheAssets(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		age := "max-age=86400"
		if r.URL.Query().Has("v") {
			age = "max-age=31536000, immutable"
		}
		w.Header().Set("Cache-Control", age)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string) {
	var buf bytes.Buffer
	err := s.pages[name].ExecuteTemplate(&buf, "base", map[string]any{
		"Title":     s.cfg.Title,
		"BaseURL":   s.baseURL(r),
		"SearchURL": s.cfg.SearchURL,
		"Assets":    s.assets,
		"Links":     s.store.List(),
		"Blank":     Link{},
		"Commands":  commands,
	})
	if err != nil {
		log.Printf("rendering %s: %v", name, err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = buf.WriteTo(w)
}

func (s *Server) openSearch(w http.ResponseWriter, r *http.Request) {
	var title, base bytes.Buffer
	_ = xml.EscapeText(&title, []byte(s.cfg.Title))
	_ = xml.EscapeText(&base, []byte(s.baseURL(r)))
	w.Header().Set("Cache-Control", "no-store")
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
