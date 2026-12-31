package main

import (
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"hash/crc32"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func newTestServer(t *testing.T, cfg Config) (*Server, http.Handler) {
	t.Helper()
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://go.lan"
	}
	s := NewServer(cfg, store)
	return s, s.Handler()
}

func ask(h http.Handler, query string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "http://go.lan/?q="+url.QueryEscape(query), nil)
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestExpand(t *testing.T) {
	for _, tt := range []struct{ link, query, want string }{
		{"https://e.com/?q=%s", "a b", "https://e.com/?q=a+b"},
		{"https://e.com/?q=%s", "c++ & x#", "https://e.com/?q=c%2B%2B+%26+x%23"},
		{"https://e.com/?q=%s", "", "https://e.com/?q="},
		{"https://e.com/%s", "owner/my repo", "https://e.com/owner/my%20repo"},
		{"https://e.com/#/find/%s", "a b", "https://e.com/#/find/a%20b"},
		{"https://e.com/%s/x?q=%s", "a b", "https://e.com/a%20b/x?q=a+b"},
		{"https://e.com/plain", "ignored", "https://e.com/plain"},
		{"https://e.com/a%20b?q=%s", "1", "https://e.com/a%20b?q=1"},
		{"https://e.com/?q=define%%3A+%s", "x", "https://e.com/?q=define%3A+x"},
		{"https://e.com/?q=%s&n=1", "100%s", "https://e.com/?q=100%25s&n=1"},
	} {
		if got := expand(tt.link, tt.query); got != tt.want {
			t.Errorf("expand(%q, %q) = %q, want %q", tt.link, tt.query, got, tt.want)
		}
	}
}

func TestSearch(t *testing.T) {
	_, h := newTestServer(t, Config{SearchURL: "https://search.test/?q=%s"})
	for _, tt := range []struct {
		query  string
		status int
		want   string // Location for redirects, otherwise the body
	}{
		{"add Wiki http://wiki.lan/%s", 200, "OK"},
		{"wiki a b", 302, "http://wiki.lan/a%20b"},
		{"WIKI", 302, "http://wiki.lan/"},
		{"  wiki  x ", 302, "http://wiki.lan/x"},
		{"add wiki http://new.lan", 200, "OK"},
		{"wiki", 302, "http://new.lan"},
		{"remove WIKI", 200, "OK"},
		{"wiki", 302, "https://search.test/?q=wiki"},
		{"remove missing", 200, "OK"},
		{"some search c++", 302, "https://search.test/?q=some+search+c%2B%2B"},
		{"list", 302, "/list"},
		{"HELP", 302, "/help"},
		{"add", 400, "add: expected a name and a URL, got 0 arguments"},
		{"add a b c", 400, "add: expected a name and a URL, got 3 arguments"},
		{"add list http://x.lan", 400, `add: "list" is a built-in command`},
		{"add x example.com", 400, "add: the URL must be a full address, such as https://example.com"},
		{"add x javascript://x/%0aalert(1)", 400, "add: javascript: links are not allowed"},
		{"remove", 400, "remove: expected a name, got 0 arguments"},
	} {
		w := ask(h, tt.query)
		got := strings.TrimSpace(w.Body.String())
		if w.Code == 302 {
			got = w.Header().Get("Location")
		}
		if w.Code != tt.status || got != tt.want {
			t.Errorf("%q: got %d %q, want %d %q", tt.query, w.Code, got, tt.status, tt.want)
		}
	}
	if w := ask(h, "ping"); !strings.HasPrefix(w.Body.String(), "pong ") {
		t.Errorf("ping: got %q", w.Body)
	}
	for _, q := range []string{"date", "time"} {
		if w := ask(h, q); w.Code != 200 || !strings.Contains(w.Body.String(), ":") {
			t.Errorf("%s: got %d %q", q, w.Code, w.Body)
		}
	}
}

func TestSearchByForm(t *testing.T) {
	_, h := newTestServer(t, Config{SearchURL: "https://search.test/?q=%s"})
	r := httptest.NewRequest("POST", "http://go.lan/", strings.NewReader("q=hello+you"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if got := w.Header().Get("Location"); got != "https://search.test/?q=hello+you" {
		t.Errorf("got %q", got)
	}
}

func TestNoFallback(t *testing.T) {
	_, h := newTestServer(t, Config{})
	if w := ask(h, "missing"); w.Code != 404 {
		t.Errorf("got %d", w.Code)
	}
}

func TestOtherSitesCannotChangeLinks(t *testing.T) {
	for _, tt := range []struct {
		name    string
		headers []string
		status  int
	}{
		{"address bar over HTTP", nil, 200},
		{"address bar over HTTPS", []string{"Sec-Fetch-Site", "none"}, 200},
		{"own page", []string{"Referer", "http://go.lan/"}, 200},
		{"own page through a proxy", []string{"Origin", "http://public.lan"}, 200},
		{"other site over HTTPS", []string{"Sec-Fetch-Site", "cross-site"}, 403},
		{"other site by referrer", []string{"Referer", "http://evil.test/page"}, 403},
		{"other site by origin", []string{"Origin", "http://evil.test"}, 403},
		{"hidden origin", []string{"Origin", "null"}, 403},
	} {
		s, h := newTestServer(t, Config{BaseURL: "http://public.lan"})
		w := ask(h, "add x http://x.lan", tt.headers...)
		if _, saved := s.store.Get("x"); w.Code != tt.status || saved != (tt.status == 200) {
			t.Errorf("%s: got %d, saved %v", tt.name, w.Code, saved)
		}
	}
	_, h := newTestServer(t, Config{})
	if w := ask(h, "g x", "Sec-Fetch-Site", "cross-site"); w.Code != 302 {
		t.Errorf("following a link from another site: got %d", w.Code)
	}
}

func TestAddressFromRequest(t *testing.T) {
	for _, tt := range []struct {
		name, baseURL, host string
		headers             []string
		want                string
	}{
		{"direct", "", "server.lan:9999", nil, "http://server.lan:9999"},
		{"HTTPS proxy", "", "go.lan", []string{"X-Forwarded-Proto", "https"}, "https://go.lan"},
		{"proxy that changes the host", "", "golinks:8000", []string{"X-Forwarded-Proto", "https, http", "X-Forwarded-Host", "go.lan, inner"}, "https://go.lan"},
		{"bad forwarded host", "", "go.lan", []string{"X-Forwarded-Host", "evil.test/path"}, "http://go.lan"},
		{"BASEURL wins", "https://set.lan", "go.lan", []string{"X-Forwarded-Host", "other.lan"}, "https://set.lan"},
	} {
		s, _ := newTestServer(t, Config{})
		s.cfg.BaseURL = tt.baseURL
		send := func(path string, extra ...string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("GET", path, nil)
			r.Host = tt.host
			headers := append(append([]string{}, tt.headers...), extra...)
			for i := 0; i < len(headers); i += 2 {
				r.Header.Set(headers[i], headers[i+1])
			}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			return w
		}
		for path, want := range map[string]string{
			"/help":           ">" + tt.want + "/?q=%s<",
			"/opensearch.xml": `"` + tt.want + `/?q={searchTerms}"`,
		} {
			if body := send(path).Body.String(); !strings.Contains(body, want) {
				t.Errorf("%s: %s lacks %q: %s", tt.name, path, want, body)
			}
		}
		if w := send("/?q=add+x+http://x.lan", "Origin", tt.want); w.Code != 200 {
			t.Errorf("%s: own page can't change links: got %d", tt.name, w.Code)
		}
		if w := send("/?q=add+y+http://y.lan", "Origin", "http://evil.test"); w.Code != 403 {
			t.Errorf("%s: another site changed links: got %d", tt.name, w.Code)
		}
	}
}

func TestInvalidHost(t *testing.T) {
	s, _ := newTestServer(t, Config{})
	s.cfg.BaseURL = ""
	r := httptest.NewRequest("GET", "/?q=add+x+http://x.lan", nil)
	r.Host = "go.lan:port"
	r.Header.Set("Origin", "http://evil.test")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Errorf("got %d", w.Code)
	}
}

func TestPages(t *testing.T) {
	s, h := newTestServer(t, Config{Title: `Tom & "Co"`})
	if err := s.store.Put("xss", "<script>alert(1)</script>"); err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	for path, want := range map[string]string{
		"/": "<form", "/list": "wikipedia.org", "/help": "http://go.lan/?q=%s", "/healthz": "ok",
		"/static/app.js": "use strict",
	} {
		if w := get(path); w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: got %d %q", path, w.Code, w.Body)
		}
	}
	if strings.Contains(get("/list").Body.String(), "<script>alert") {
		t.Error("/list does not escape links")
	}
	if !strings.Contains(get("/list").Body.String(), `data-link="https://en.wikipedia.org/?search=%s"`) {
		t.Error("/list changes the URL that the editor reads")
	}
	if w := get("/missing"); w.Code != 404 {
		t.Errorf("/missing: got %d", w.Code)
	}
	if w := get("/static/"); w.Code != 404 {
		t.Errorf("/static/ lists files: got %d", w.Code)
	}
	var doc struct {
		ShortName string
		Url       []struct {
			Template string `xml:"template,attr"`
		}
	}
	if err := xml.Unmarshal(get("/opensearch.xml").Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ShortName != `Tom & "Co"` || len(doc.Url) != 2 || doc.Url[0].Template != "http://go.lan/?q={searchTerms}" {
		t.Errorf("opensearch: got %+v", doc)
	}
}

func TestChangeLinks(t *testing.T) {
	s, h := newTestServer(t, Config{})
	post := func(body string, headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://go.lan/api/links", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// Renaming is one change, and names are saved in lowercase.
	w := post(`{"set":{"Git":"https://github.com/%s"},"remove":["gh"]}`, "Origin", "http://go.lan")
	var all map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &all); err != nil || w.Code != 200 {
		t.Fatalf("got %d %q", w.Code, w.Body)
	}
	if _, old := all["gh"]; old || all["git"] != "https://github.com/%s" || len(all) != len(defaultLinks) {
		t.Errorf("after a rename: %v", all)
	}

	before := s.store.List()
	for _, tt := range []struct {
		body    string
		headers []string
		status  int
	}{
		{`{"set":{"ok":"http://ok.lan","bad":"example.com"}}`, nil, 400},
		{`{"set":{"":"http://x.lan"}}`, nil, 400},
		{`{"set":{"a b":"http://x.lan"}}`, nil, 400},
		{`{"set":{"x":"http://x.lan/a b"}}`, nil, 400},
		{`{"set":{"list":"http://x.lan"}}`, nil, 400},
		{`{"set":{"":""},"restore":true}`, nil, 400},
		{`nope`, nil, 400},
		{`{"remove":["g"]}`, []string{"Content-Type", "text/plain"}, 415},
		{`{"remove":["g"]}`, []string{"Origin", "http://evil.test"}, 403},
	} {
		if w := post(tt.body, tt.headers...); w.Code != tt.status {
			t.Errorf("%s: got %d, want %d", tt.body, w.Code, tt.status)
		}
	}
	if !reflect.DeepEqual(s.store.List(), before) {
		t.Error("a refused change altered the links")
	}
	if w := post(`{"set":{"old":"example.com"},"restore":true}`); w.Code != 200 {
		t.Errorf("restoring an imported link: got %d %q", w.Code, w.Body)
	}
}

func TestSuggest(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("q") == "fail" {
			w.WriteHeader(500)
			return
		}
		_, _ = io.WriteString(w, `["`+r.FormValue("q")+`",["one"]]`)
	}))
	defer upstream.Close()
	_, h := newTestServer(t, Config{SuggestURL: upstream.URL + "/?q=%s"})
	for query, want := range map[string]string{"a b": `["a b",["one"]]`, "fail": `["fail",[]]`} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/suggest?q="+url.QueryEscape(query), nil))
		if w.Code != 200 || w.Body.String() != want {
			t.Errorf("%q: got %d %q", query, w.Code, w.Body)
		}
	}
}

func TestStorePersists(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != len(defaultLinks) {
		t.Errorf("a new store has %d links", len(s.List()))
	}
	if err := s.Put("x", "http://x.lan"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("g"); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reopened.List(), s.List()) {
		t.Errorf("got %v after reopening, want %v", reopened.List(), s.List())
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("leftover files: %v", files)
	}
}

func TestStoreRejectsDamagedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, storeFile)
	if err := os.WriteFile(path, []byte("{oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(dir); err == nil {
		t.Error("opened a damaged file")
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{oops" {
		t.Error("the damaged file was overwritten")
	}
}

// testdata/legacy.db was written by the brokenscripts/golinks image. It has an
// overwritten link (foo), a removed default (gm) and a mixed-case name (Mixed).
func TestImportFromOriginal(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/legacy.db")); err != nil {
		t.Fatal(err)
	}
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"foo":   "https://example.com/s2?q=%s",
		"mixed": "https://example.com/m",
		"enc":   "https://e.com/a%20b?q=%s",
		"wp":    "http://en.wikipedia.org/?search=%s",
	} {
		if got, _ := s.Get(name); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	if _, ok := s.Get("gm"); ok {
		t.Error("a removed link was imported")
	}
	if n := len(s.List()); n != 16 {
		t.Errorf("imported %d links, want 16", n)
	}

	// The import happens once: later removals must stick.
	if err := s.Delete("foo"); err != nil {
		t.Fatal(err)
	}
	if s, err = OpenStore(dir); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("foo"); ok {
		t.Error("the import ran again")
	}
}

func legacyRecord(key, value string) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(key)))
	b = binary.BigEndian.AppendUint64(b, uint64(len(value)))
	b = append(b, key+value...)
	b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE([]byte(value)))
	return binary.BigEndian.AppendUint64(b, 0)
}

func TestReadLegacyEdgeCases(t *testing.T) {
	good := legacyRecord("bookmark_a", "http://a")
	damaged := append([]byte{}, good...)
	damaged[24] ^= 1 // inside the value

	for _, tt := range []struct {
		name  string
		files []string
		want  map[string]string // nil means an error
	}{
		{"later file wins", []string{string(good), string(legacyRecord("bookmark_a", "http://b"))}, map[string]string{"a": "http://b"}},
		{"cut off at the end", []string{string(good) + string(good[:20])}, map[string]string{"a": "http://a"}},
		{"cut off in an earlier file", []string{string(good[:20]), string(good)}, nil},
		{"bad checksum", []string{string(damaged)}, nil},
		{"working name beats unusable one", []string{string(good) + string(legacyRecord("bookmark_A", "http://b"))}, map[string]string{"a": "http://a"}},
	} {
		dir := t.TempDir()
		files := map[string]string{"config.json": `{"db_version":1}`}
		for i, f := range tt.files {
			files["00000000"+string(rune('0'+i))+".data"] = f
		}
		for name, content := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		got, err := readLegacy(dir)
		if (err != nil) != (tt.want == nil) || !maps.Equal(got, tt.want) {
			t.Errorf("%s: got %v, %v", tt.name, got, err)
		}
	}
}

func TestLoadConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "golinks.cfg")
	content := "# comment\n\nbind 127.0.0.1:1\ntitle=From file\nsearchURL https://d.test/?q=%s&a=b\n"
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"CONFIG": file, "TITLE": "From env", "BASEURL": "https://go.lan/", "BIND": "127.0.0.1:2"}
	cfg, err := LoadConfig([]string{"-bind", "127.0.0.1:3"}, func(k string) string { return env[k] }, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Bind != "127.0.0.1:3" || cfg.Title != "From env" || cfg.SearchURL != "https://d.test/?q=%s&a=b" ||
		cfg.BaseURL != "https://go.lan" || cfg.DBPath != "search.db" {
		t.Errorf("got %+v", cfg)
	}

	noEnv := func(string) string { return "" }
	if cfg, err := LoadConfig(nil, noEnv, io.Discard); err != nil || cfg.Bind != "0.0.0.0:8000" || cfg.BaseURL != "" {
		t.Errorf("without settings: got %+v, %v", cfg, err)
	}
	if _, err := LoadConfig([]string{"-baseURL", "go.lan"}, noEnv, io.Discard); err == nil {
		t.Error("accepted a baseURL without http://")
	}
	if err := os.WriteFile(file, []byte("baseurl http://x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig([]string{"-config", file}, noEnv, io.Discard); err == nil {
		t.Error("accepted an unknown setting")
	}
}
