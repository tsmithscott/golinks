package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const storeFile = "links.json"

// Link is a named shortcut.
type Link struct {
	Name string
	URL  string
}

// Store keeps links in memory and saves them to a JSON file on every change.
type Store struct {
	mu    sync.RWMutex
	path  string
	links map[string]string
}

type storeContents struct {
	Version int               `json:"version"`
	Links   map[string]string `json:"links"`
}

// OpenStore loads the links in dir. The first time it runs it imports them from
// an original golinks database in the same directory, or, if there isn't one,
// starts with the default links.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, storeFile)}

	raw, err := os.ReadFile(s.path)
	switch {
	case err == nil:
		var c storeContents
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
		if c.Version != 1 {
			return nil, fmt.Errorf("%s: unsupported version %d", s.path, c.Version)
		}
		if c.Links == nil {
			c.Links = map[string]string{}
		}
		s.links = c.Links
		return s, nil
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}

	var links map[string]string
	if hasLegacyData(dir) {
		if links, err = readLegacy(dir); err != nil {
			return nil, fmt.Errorf("importing the original golinks database: %w", err)
		}
		log.Printf("imported %d links from the original golinks database in %s", len(links), dir)
	} else {
		links = maps.Clone(defaultLinks)
	}
	if err := s.save(links); err != nil {
		return nil, err
	}
	return s, nil
}

// Get returns the URL for a name, ignoring case.
func (s *Store) Get(name string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.links[strings.ToLower(name)]
	return u, ok
}

// List returns every link, sorted by name.
func (s *Store) List() []Link {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]Link, 0, len(s.links))
	for name, u := range s.links {
		list = append(list, Link{name, u})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

// Put adds or replaces a link.
func (s *Store) Put(name, url string) error {
	return s.Change(map[string]string{name: url}, nil)
}

// Delete removes a link. Removing one that doesn't exist is not an error.
func (s *Store) Delete(name string) error {
	return s.Change(nil, []string{name})
}

// Change removes and then sets links, saving them all together or not at all.
func (s *Store) Change(set map[string]string, remove []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	links := maps.Clone(s.links)
	for _, name := range remove {
		delete(links, strings.ToLower(name))
	}
	for name, url := range set {
		links[strings.ToLower(name)] = url
	}
	return s.save(links)
}

// save writes a new file and renames it into place, so that a crash can't leave
// a half-written one, and only then updates the links in memory.
func (s *Store) save(links map[string]string) error {
	raw, err := json.MarshalIndent(storeContents{Version: 1, Links: links}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), storeFile+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails harmlessly after the rename
	_, err = tmp.Write(append(raw, '\n'))
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return err
	}
	s.links = links
	return nil
}

// defaultLinks has the same names as the original's defaults, with outdated
// addresses updated.
var defaultLinks = map[string]string{
	"g":    "https://www.google.com/search?q=%s",
	"gl":   "https://www.google.com/search?q=%s&btnI",
	"gh":   "https://github.com/search?q=%s",
	"go":   "https://pkg.go.dev/search?q=%s",
	"wp":   "https://en.wikipedia.org/?search=%s",
	"py":   "https://docs.python.org/3/search.html?q=%s",
	"py3":  "https://docs.python.org/3/search.html?q=%s",
	"yt":   "https://www.youtube.com/results?search_query=%s",
	"gim":  "https://www.google.com/search?q=%s&tbm=isch",
	"gdef": "https://www.google.com/search?q=define%3A+%s",
	"imdb": "https://www.imdb.com/find?q=%s",
	"gm":   "https://maps.google.com/maps?q=%s",
}
