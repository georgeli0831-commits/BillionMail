package abtracking

import (
	"bytes"
	"errors"
	"io"
	"strings"

	"golang.org/x/net/html"
)

// RenderVariantB tracks exactly one approved wholesale anchor. It keeps the
// remaining HTML bytes, including the independent unsubscribe target, intact.
func RenderVariantB(body string, links Links) (string, error) {
	if links.Open == "" || links.Click == "" {
		return "", errUnavailable
	}
	pixel := `<img src="` + html.EscapeString(links.Open) + `" alt="" width="1" height="1" style="display:block;border:0" />`
	t := html.NewTokenizer(strings.NewReader(body))
	var out strings.Builder
	out.Grow(len(body) + len(pixel) + len(links.Click))
	businessLinks := 0
	pixelWritten := false
	for {
		kind := t.Next()
		if kind == html.ErrorToken {
			if !errors.Is(t.Err(), io.EOF) || businessLinks != 1 {
				return "", errUnavailable
			}
			if !pixelWritten {
				out.WriteString(pixel)
			}
			return out.String(), nil
		}
		raw := t.Raw()
		switch kind {
		case html.StartTagToken:
			// Token normalization can modify bytes in the source buffer.
			raw = bytes.Clone(raw)
			token := t.Token()
			if token.Data == "a" {
				for i, attr := range token.Attr {
					if attr.Key == "href" && attr.Val == WholesaleURL {
						businessLinks++
						token.Attr[i].Val = links.Click
						raw = []byte(token.String())
					}
				}
			}
		case html.EndTagToken:
			if !pixelWritten && strings.EqualFold(strings.TrimSpace(string(raw)), "</body>") {
				out.WriteString(pixel)
				pixelWritten = true
			}
		}
		out.Write(raw)
	}
}
