// Package store holds the link data and persists it as a single JSON file.
package store

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// DefaultTheme is used when no theme is set or the chosen one does not exist.
const DefaultTheme = "tokyo-night"

const (
	maxGroups     = 100
	maxLinks      = 500 // per group
	maxTextLength = 200
)

// Link is a single entry on the page.
type Link struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// Icon is either the name of an icon from the bundled collection
	// (e.g. "jellyfin") or an absolute http(s) URL. May be empty.
	Icon string `json:"icon,omitempty"`
}

// Group is a titled section of links.
type Group struct {
	Name  string `json:"name"`
	Links []Link `json:"links"`
}

// Data is the whole document that is stored on disk and edited in the browser.
type Data struct {
	// Version increases with every save and is used to detect stale edits.
	Version int     `json:"version"`
	Title   string  `json:"title"`
	Theme   string  `json:"theme"`
	Groups  []Group `json:"groups"`
}

var iconName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// ValidationError means the document itself is wrong, as opposed to a
// problem with storing it. Its message is meant to be shown to the user.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Validate checks that the document is safe to store and render.
// A failure is always a *ValidationError.
func (d *Data) Validate() error {
	if err := d.validate(); err != nil {
		return &ValidationError{Msg: err.Error()}
	}
	return nil
}

func (d *Data) validate() error {
	if err := checkText("title", d.Title); err != nil {
		return err
	}
	if len(d.Groups) > maxGroups {
		return fmt.Errorf("too many groups (max %d)", maxGroups)
	}
	for gi, g := range d.Groups {
		if err := checkText(fmt.Sprintf("group %d name", gi+1), g.Name); err != nil {
			return err
		}
		if len(g.Links) > maxLinks {
			return fmt.Errorf("group %q: too many links (max %d)", g.Name, maxLinks)
		}
		for li, l := range g.Links {
			where := fmt.Sprintf("group %q link %d", g.Name, li+1)
			if err := checkText(where+" name", l.Name); err != nil {
				return err
			}
			if err := checkURL(l.URL); err != nil {
				return fmt.Errorf("%s: url: %w", where, err)
			}
			if l.Icon != "" && !iconName.MatchString(l.Icon) {
				if err := checkURL(l.Icon); err != nil {
					return fmt.Errorf("%s: icon must be an icon name or an http(s) URL", where)
				}
			}
		}
	}
	return nil
}

func checkText(field, s string) error {
	switch {
	case strings.TrimSpace(s) == "":
		return fmt.Errorf("%s must not be empty", field)
	case utf8.RuneCountInString(s) > maxTextLength:
		return fmt.Errorf("%s is too long (max %d characters)", field, maxTextLength)
	}
	return nil
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("must start with http:// or https://")
	}
	if u.Host == "" {
		return errors.New("missing host")
	}
	return nil
}

// Default is the document written on first start.
func Default() Data {
	return Data{
		Version: 1,
		Title:   "Homepage",
		Theme:   DefaultTheme,
		Groups: []Group{
			{Name: "Media", Links: []Link{
				{Name: "Jellyfin", URL: "https://jellyfin.example.com", Icon: "jellyfin"},
				{Name: "Immich", URL: "https://photos.example.com", Icon: "immich"},
			}},
			{Name: "Tools", Links: []Link{
				{Name: "Grafana", URL: "https://grafana.example.com", Icon: "grafana"},
				{Name: "Gitea", URL: "https://git.example.com", Icon: "gitea"},
			}},
		},
	}
}
