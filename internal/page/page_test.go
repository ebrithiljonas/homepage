package page

import (
	"strings"
	"testing"

	"github.com/ebrithiljonas/homepage/internal/store"
	"github.com/ebrithiljonas/homepage/web"
)

func render(t *testing.T, d store.Data, edit bool, icons ...string) string {
	t.Helper()
	url := func(n string) string {
		for _, i := range icons {
			if i == n {
				return "/icons/" + n + ".svg"
			}
		}
		return ""
	}
	r, err := New(web.Template(), web.Style(), web.EditStyle(), url)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Render(d, ":root{--bg:#000}", edit)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestRender(t *testing.T) {
	d := store.Data{Title: "My <Lab>", Groups: []store.Group{
		{Name: "Media", Links: []store.Link{
			{Name: "Jellyfin", URL: "https://www.jf.example.com/web", Icon: "jellyfin"},
			{Name: "unknown", URL: "https://a.example.com", Icon: "nope"},
			{Name: "Remote", URL: "https://b.example.com", Icon: "https://cdn.example.com/x.png"},
		}},
	}}
	out := render(t, d, false, "jellyfin")

	for _, want := range []string{
		"<title>My &lt;Lab&gt;</title>",
		":root{--bg:#000}",
		`href="https://www.jf.example.com/web"`,
		`<span class="host">jf.example.com</span>`,
		`src="/icons/jellyfin.svg"`,
		`src="https://cdn.example.com/x.png"`,
		`<span class="mono" aria-hidden="true">U</span>`, // unknown icon -> letter
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "<script") {
		t.Error("page must not contain scripts")
	}
}

func TestRenderEmpty(t *testing.T) {
	out := render(t, store.Data{Title: "Empty"}, false)
	if !strings.Contains(out, "No links yet.") {
		t.Errorf("missing empty state:\n%s", out)
	}
}

func TestRenderEscapesUnsafeURL(t *testing.T) {
	// Validation rejects this earlier; the template must be safe regardless.
	d := store.Data{Title: "T", Groups: []store.Group{
		{Name: "G", Links: []store.Link{{Name: "x", URL: "javascript:alert(1)"}}},
	}}
	if out := render(t, d, false); strings.Contains(out, `href="javascript:`) {
		t.Errorf("javascript: URL was rendered:\n%s", out)
	}
}

func TestEditVariant(t *testing.T) {
	d := store.Data{Title: "T", Groups: []store.Group{{Name: "G", Links: []store.Link{{Name: "x", URL: "https://x.example.com"}}}}}

	view := render(t, d, false)
	if !strings.Contains(view, `href="/?edit"`) || strings.Contains(view, "<script") {
		t.Error("view page needs the edit link and no script")
	}

	edit := render(t, d, true)
	if !strings.Contains(edit, `<script src="/edit.js" defer>`) || strings.Contains(edit, `href="/?edit"`) {
		t.Error("edit page needs the script and no edit link")
	}
	if !strings.Contains(edit, ".ed-bar") {
		t.Error("edit page is missing the editor CSS")
	}
	if strings.Contains(view, ".ed-bar") {
		t.Error("view page must not carry the editor CSS")
	}
}
