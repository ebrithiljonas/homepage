// Package page renders the link page to HTML.
package page

import (
	"bytes"
	"html/template"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/ebrithiljonas/homepage/internal/store"
)

// IconPath is the URL prefix under which bundled icons are served.
const IconPath = "/icons/"

// Renderer turns store data into a complete HTML document.
type Renderer struct {
	tmpl      *template.Template
	style     template.CSS
	editStyle template.CSS
	// hasIcon reports whether a bundled icon with this name exists.
	hasIcon func(name string) bool
}

// New parses the page template. style is the shared layout CSS, editStyle the
// extra CSS of the editing variant.
func New(tmpl, style, editStyle string, hasIcon func(string) bool) (*Renderer, error) {
	t, err := template.New("index").Parse(tmpl)
	if err != nil {
		return nil, err
	}
	return &Renderer{
		tmpl:      t,
		style:     template.CSS(style),
		editStyle: template.CSS(editStyle),
		hasIcon:   hasIcon,
	}, nil
}

type view struct {
	Title     string
	ThemeCSS  template.CSS
	Style     template.CSS
	EditStyle template.CSS
	// Edit selects the editing variant: it loads the editor script instead
	// of showing the "Edit" link.
	Edit   bool
	Groups []groupView
}

type groupView struct {
	Name string
	// Lazy is false for the first group so its icons load immediately.
	Lazy  bool
	Links []linkView
}

type linkView struct {
	Name    string
	URL     string
	Host    string
	IconSrc string // empty means: show the letter instead
	Letter  string
}

// Render produces the HTML for d, styled with themeCSS. With edit set it
// produces the editing variant of the page.
func (r *Renderer) Render(d store.Data, themeCSS string, edit bool) ([]byte, error) {
	v := view{
		Title: d.Title,
		// The theme CSS is trusted: it comes from the embedded set or from
		// the operator's own themes directory, never from the editor.
		ThemeCSS:  template.CSS(themeCSS),
		Style:     r.style,
		EditStyle: r.editStyle,
		Edit:      edit,
	}
	for gi, g := range d.Groups {
		gv := groupView{Name: g.Name, Lazy: gi > 0}
		for _, l := range g.Links {
			gv.Links = append(gv.Links, linkView{
				Name:    l.Name,
				URL:     l.URL,
				Host:    host(l.URL),
				IconSrc: r.iconSrc(l.Icon),
				Letter:  letter(l.Name),
			})
		}
		v.Groups = append(v.Groups, gv)
	}

	var buf bytes.Buffer
	if err := r.tmpl.Execute(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (r *Renderer) iconSrc(icon string) string {
	switch {
	case icon == "":
		return ""
	case strings.HasPrefix(icon, "http://"), strings.HasPrefix(icon, "https://"):
		return icon
	case r.hasIcon(icon):
		return IconPath + icon + ".svg"
	}
	return ""
}

func host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Host, "www.")
}

func letter(name string) string {
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(name))
	return strings.ToUpper(string(r))
}
