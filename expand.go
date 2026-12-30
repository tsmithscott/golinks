package main

import (
	"net/url"
	"strings"
)

// expand fills every %s in a link's URL with the query, escaped for where it
// appears. Slashes are kept in the path so that "https://github.com/%s" works
// with "owner/repo". A URL without %s is returned unchanged.
//
// The original needed "%%" to write a literal percent sign. No valid URL
// contains "%%", so it is still read that way.
func expand(link, query string) string {
	link = strings.ReplaceAll(link, "%%", "%")
	parts := strings.Split(link, "%s")

	var b strings.Builder
	b.WriteString(parts[0])
	for _, part := range parts[1:] {
		before := b.String()
		if strings.Contains(before, "?") && !strings.Contains(before, "#") {
			b.WriteString(url.QueryEscape(query))
		} else {
			segments := strings.Split(query, "/")
			for i := range segments {
				segments[i] = url.PathEscape(segments[i])
			}
			b.WriteString(strings.Join(segments, "/"))
		}
		b.WriteString(part)
	}
	return b.String()
}
