// Package web embeds the static assets of the page: template, layout CSS and
// the built-in themes.
package web

import (
	"embed"
	"io/fs"
)

//go:embed index.html style.css edit.css edit.js
var files embed.FS

//go:embed themes/*.css
var themes embed.FS

// Template is the page template (html/template syntax).
func Template() string { return read("index.html") }

// Style is the layout CSS shared by all themes.
func Style() string { return read("style.css") }

// EditStyle is the extra CSS that is only part of the editing page.
func EditStyle() string { return read("edit.css") }

// EditScript is the editor, loaded only on the editing page.
func EditScript() []byte { return []byte(read("edit.js")) }

// Themes returns the built-in themes as a flat filesystem of <name>.css files.
func Themes() fs.FS {
	sub, err := fs.Sub(themes, "themes")
	if err != nil {
		panic(err) // the directory is embedded at compile time
	}
	return sub
}

func read(name string) string {
	b, err := files.ReadFile(name)
	if err != nil {
		panic(err) // embedded at compile time
	}
	return string(b)
}
