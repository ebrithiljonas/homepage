package page

import (
	"strings"
	"testing"

	"github.com/jonas/homepage/internal/store"
	"github.com/jonas/homepage/web"
)

func render(t *testing.T, d store.Data, icons ...string) string {
	t.Helper()
	has := func(n string) bool {
		for _, i := range icons {
			if i == n {
				return true
			}
		}
		return false
	}
	r, err := New(web.Template(), web.Style(), has)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Render(d, ":root{--bg:#000}")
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
	out := render(t, d, "jellyfin")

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
	out := render(t, store.Data{Title: "Empty"})
	if !strings.Contains(out, "No links yet.") {
		t.Errorf("missing empty state:\n%s", out)
	}
}

func TestRenderEscapesUnsafeURL(t *testing.T) {
	// Validation rejects this earlier; the template must be safe regardless.
	d := store.Data{Title: "T", Groups: []store.Group{
		{Name: "G", Links: []store.Link{{Name: "x", URL: "javascript:alert(1)"}}},
	}}
	if out := render(t, d); strings.Contains(out, `href="javascript:`) {
		t.Errorf("javascript: URL was rendered:\n%s", out)
	}
}
