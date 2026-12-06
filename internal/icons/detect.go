package icons

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
)

// detect decides the format from the file contents, never from the file
// name or the declared content type, and returns the extension to store it
// under.
func detect(data []byte) (string, error) {
	if len(data) == 0 {
		return "", &InvalidError{"the file is empty"}
	}
	switch http.DetectContentType(data) {
	case "image/png":
		return "png", nil
	case "image/jpeg":
		return "jpg", nil
	case "image/webp":
		return "webp", nil
	}
	if isSVG(data) {
		return "svg", nil
	}
	return "", &InvalidError{"unsupported file, use SVG, PNG, WebP or JPEG"}
}

// isSVG reports whether data is a well-formed XML document whose root is <svg>.
func isSVG(data []byte) bool {
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	dec.Strict = false // real-world SVGs often use HTML entities
	seenRoot := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return seenRoot
		}
		if err != nil {
			return false
		}
		if start, ok := tok.(xml.StartElement); ok && !seenRoot {
			if start.Name.Local != "svg" {
				return false
			}
			seenRoot = true
		}
	}
}
