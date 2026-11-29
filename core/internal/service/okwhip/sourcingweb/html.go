package sourcingweb

import (
	"billionmail-core/internal/service/okwhip/channelcontact/syntax"
	"bytes"
	"context"
	"io"
	"strings"

	"golang.org/x/net/html"
)

type openTag struct {
	name         string
	hidden       bool
	whatsappHref string
}

func htmlText(ctx context.Context, body []byte) (string, error) {
	tokens := html.NewTokenizer(bytes.NewReader(body))
	stack := []openTag{}
	hidden := 0
	var out strings.Builder
	links := map[string]bool{}
	appendVisibleLink := func() {
		for i := len(stack) - 1; i >= 0; i-- {
			href := stack[i].whatsappHref
			if href == "" {
				continue
			}
			stack[i].whatsappHref = ""
			if len(links) < 20 && !links[href] {
				out.WriteByte(' ')
				out.WriteString(href)
				out.WriteByte(' ')
				links[href] = true
			}
			return
		}
	}
	for {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		kind := tokens.Next()
		switch kind {
		case html.ErrorToken:
			if tokens.Err() == io.EOF {
				return out.String(), nil
			}
			return "", ErrContentType
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			name := strings.ToLower(token.Data)
			blocked := blockedTag(name)
			href := ""
			for _, attribute := range token.Attr {
				key, value := strings.ToLower(attribute.Key), strings.ToLower(strings.TrimSpace(attribute.Val))
				if key == "hidden" || key == "aria-hidden" && value == "true" {
					blocked = true
				}
				if key == "style" {
					value = strings.ReplaceAll(strings.ReplaceAll(value, " ", ""), "\t", "")
					if strings.Contains(value, "display:none") || strings.Contains(value, "visibility:hidden") {
						blocked = true
					}
				}
				if name == "a" && key == "href" {
					if _, err := syntax.ParseWhatsAppURL(attribute.Val); err == nil {
						href = attribute.Val
					}
				}
			}
			// HTML self-closing syntax does not close ordinary non-void elements.
			// Keeping them open also avoids exposing text from malformed hidden tags.
			if !voidTag(name) {
				if len(stack) >= 512 {
					return "", ErrContentType
				}
				stack = append(stack, openTag{name: name, hidden: blocked, whatsappHref: href})
				if blocked {
					hidden++
				}
			}
			if hidden == 0 {
				if name == "img" && !blocked {
					appendVisibleLink()
				}
				out.WriteByte(' ')
			}
		case html.EndTagToken:
			name := strings.ToLower(tokens.Token().Data)
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].name == name {
					for _, tag := range stack[i:] {
						if tag.hidden {
							hidden--
						}
					}
					stack = stack[:i]
					break
				}
			}
			if hidden == 0 {
				out.WriteByte(' ')
			}
		case html.TextToken:
			if hidden == 0 {
				text := tokens.Text()
				if strings.TrimSpace(string(text)) != "" {
					appendVisibleLink()
				}
				out.Write(text)
				out.WriteByte(' ')
			}
		}
		if out.Len() > MaxPageBytes {
			return "", ErrBodyLimit
		}
	}
}

func blockedTag(name string) bool {
	switch name {
	case "script", "style", "noscript", "template", "svg", "canvas", "head", "iframe", "object":
		return true
	}
	return false
}
func voidTag(name string) bool {
	switch name {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	}
	return false
}
