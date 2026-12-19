package bulkmail

import (
	"strings"

	"golang.org/x/net/html"
)

// campaignBodyText produces inert text, including link destinations, without
// loading remote assets or generating recipient-specific unsubscribe tokens.
func campaignBodyText(source string) (string, error) {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", ErrCampaignTemplate
	}
	var text strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
			return
		}
		if n.Type != html.DocumentNode && n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case "head", "script", "style", "template", "iframe", "object", "noscript":
			return
		case "img":
			for _, attr := range n.Attr {
				if attr.Key == "alt" && attr.Val != "" {
					text.WriteString(" [" + attr.Val + "] ")
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
		switch n.Data {
		case "br", "p", "div", "li", "tr", "section", "h1", "h2", "h3", "h4", "h5", "h6":
			text.WriteByte('\n')
		case "td", "th":
			text.WriteByte(' ')
		case "a":
			for _, attr := range n.Attr {
				if attr.Key == "href" && attr.Val != "" {
					text.WriteString(" [" + attr.Val + "]")
				}
			}
		}
	}
	visit(doc)
	lines := strings.Split(text.String(), "\n")
	visible := lines[:0]
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			visible = append(visible, trimmed)
		}
	}
	return strings.ReplaceAll(strings.Join(visible, "\n"), "__OKWHIP_U2_UNSUBSCRIBE_URL__", "个人退订链接，发送时生成"), nil
}
