package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
)

// Config holds the settings, whose names match the original golinks image.
type Config struct {
	Bind       string
	BaseURL    string
	DBPath     string
	Title      string
	SearchURL  string
	SuggestURL string

	ShowVersion bool
}

// LoadConfig resolves settings from, in order of precedence: command-line
// flags, environment variables, the config file, and the defaults.
func LoadConfig(args []string, getenv func(string) string, output io.Writer) (Config, error) {
	var cfg Config
	var file string

	fs := flag.NewFlagSet("golinks", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.StringVar(&cfg.Bind, "bind", "0.0.0.0:8000", "address and port to listen on")
	fs.StringVar(&cfg.BaseURL, "baseURL", "", "URL browsers use to reach this server (default: the address each request came to)")
	fs.StringVar(&cfg.DBPath, "dbpath", "search.db", "directory to store links in")
	fs.StringVar(&cfg.Title, "title", "Golinks", "search engine name shown by browsers")
	fs.StringVar(&cfg.SearchURL, "searchURL", "https://www.google.com/search?q=%s&btnK", "where unmatched searches go")
	fs.StringVar(&cfg.SuggestURL, "suggestURL", "https://suggestqueries.google.com/complete/search?client=firefox&q=%s", "source of search suggestions")
	fs.StringVar(&file, "config", getenv("CONFIG"), "optional config file")
	fs.BoolVar(&cfg.ShowVersion, "v", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}

	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	fromFile := map[string]string{}
	if file != "" {
		var err error
		if fromFile, err = readConfigFile(file); err != nil {
			return cfg, err
		}
	}

	for _, name := range []string{"bind", "baseURL", "dbpath", "title", "searchURL", "suggestURL"} {
		value, inFile := fromFile[name]
		delete(fromFile, name)
		if set[name] {
			continue
		}
		if env := getenv(strings.ToUpper(name)); env != "" {
			value = env
		} else if !inFile {
			continue
		}
		if err := fs.Set(name, value); err != nil {
			return cfg, err
		}
	}
	for name := range fromFile {
		return cfg, fmt.Errorf("%s: unknown setting %q (names are case sensitive)", file, name)
	}

	if cfg.BaseURL == "" {
		return cfg, nil
	}
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return cfg, errors.New("baseURL must be a full address starting with http:// or https://")
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return cfg, nil
}

// readConfigFile parses lines of "name value" or "name=value".
func readConfigFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	values := map[string]string{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value := line, ""
		if i := strings.IndexAny(line, " \t="); i >= 0 {
			name = line[:i]
			value = strings.TrimSpace(line[i:])
			value = strings.TrimSpace(strings.TrimPrefix(value, "="))
		}
		values[name] = value
	}
	return values, scanner.Err()
}
