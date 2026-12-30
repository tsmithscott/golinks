package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

type command struct {
	Name  string
	Usage string
	Desc  string

	changes bool // modifies links, so other sites must not be able to trigger it
	run     func(s *Server, w http.ResponseWriter, r *http.Request, args []string) error
}

var commands []command

// Filled in here because add checks new names against this list.
func init() {
	commands = []command{
		{
			Name: "add", Usage: "add [name] [url]", changes: true,
			Desc: "Add a link, or replace the one with that name. Any %s in the URL becomes what you type after the name.",
			run: func(s *Server, w http.ResponseWriter, _ *http.Request, args []string) error {
				if len(args) != 2 {
					return fmt.Errorf("expected a name and a URL, got %d arguments", len(args))
				}
				if err := validateLink(args[0], args[1]); err != nil {
					return err
				}
				if err := s.store.Put(args[0], args[1]); err != nil {
					return saveError{err}
				}
				return writeText(w, "OK")
			},
		},
		{
			Name: "date", Usage: "date", Desc: "Show the current date and time in UTC.",
			run: func(_ *Server, w http.ResponseWriter, _ *http.Request, _ []string) error {
				return writeText(w, time.Now().UTC().Format(http.TimeFormat))
			},
		},
		{
			Name: "help", Usage: "help", Desc: "Show how to use golinks.",
			run: func(_ *Server, w http.ResponseWriter, r *http.Request, _ []string) error {
				http.Redirect(w, r, "/help", http.StatusFound)
				return nil
			},
		},
		{
			Name: "list", Usage: "list", Desc: "Show all links and commands.",
			run: func(_ *Server, w http.ResponseWriter, r *http.Request, _ []string) error {
				http.Redirect(w, r, "/list", http.StatusFound)
				return nil
			},
		},
		{
			Name: "ping", Usage: "ping", Desc: "Reply with pong and the UNIX timestamp.",
			run: func(_ *Server, w http.ResponseWriter, _ *http.Request, _ []string) error {
				return writeText(w, fmt.Sprintf("pong %d", time.Now().Unix()))
			},
		},
		{
			Name: "remove", Usage: "remove [name]", Desc: "Remove a link.", changes: true,
			run: func(s *Server, w http.ResponseWriter, _ *http.Request, args []string) error {
				if len(args) != 1 {
					return fmt.Errorf("expected a name, got %d arguments", len(args))
				}
				if err := s.store.Delete(args[0]); err != nil {
					return saveError{err}
				}
				return writeText(w, "OK")
			},
		},
		{
			Name: "time", Usage: "time", Desc: "Show the current time in the server's time zone.",
			run: func(_ *Server, w http.ResponseWriter, _ *http.Request, _ []string) error {
				return writeText(w, time.Now().Format("15:04:05"))
			},
		},
	}
}

// saveError marks a failure to write to disk, as opposed to a mistyped command.
type saveError struct{ error }

func findCommand(name string) (command, bool) {
	for _, c := range commands {
		if strings.EqualFold(c.Name, name) {
			return c, true
		}
	}
	return command{}, false
}

func validateLink(name, link string) error {
	if name == "" || strings.ContainsFunc(name, unicode.IsSpace) {
		return errors.New("the name must not be empty or contain spaces")
	}
	if c, ok := findCommand(name); ok {
		return fmt.Errorf("%q is a built-in command", c.Name)
	}
	if strings.ContainsFunc(link, unicode.IsSpace) {
		return errors.New("the URL must not contain spaces")
	}
	if strings.HasPrefix(link, "/") {
		return nil
	}
	scheme, _, ok := strings.Cut(link, ":")
	if !ok || !strings.Contains(link, "://") {
		return errors.New("the URL must be a full address, such as https://example.com")
	}
	if _, err := url.Parse(scheme + ":"); err != nil || strings.Contains(scheme, "%") {
		return errors.New("the URL must be a full address, such as https://example.com")
	}
	switch strings.ToLower(scheme) {
	case "javascript", "data", "vbscript":
		return fmt.Errorf("%s: links are not allowed", scheme)
	}
	return nil
}

func writeText(w http.ResponseWriter, text string) error {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(text))
	return nil
}
