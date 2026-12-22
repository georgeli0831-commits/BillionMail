package outreachsmtp

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Design is shared by the reviewed copies. Only the "letter" block receives
// personalized content. No markup, style, header or delivery fields are accepted.
type Design struct {
	Theme  string        `json:"theme"`
	Blocks []DesignBlock `json:"blocks"`
}
type DesignBlock struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	Src  string `json:"src,omitempty"`
	Href string `json:"href,omitempty"`
}

var themeColors = map[string]string{"forest": "#126347", "navy": "#234675", "clay": "#994321"}
var waLink = regexp.MustCompile(`^https://wa\.me/[1-9][0-9]{7,14}(\?text=[A-Za-z0-9_.!~*'()%-]+)?$`)

func designLiteral(s string) bool {
	return !strings.Contains(s, "{{") && !strings.Contains(s, "}}") && !strings.Contains(s, "【联系人】") && !strings.Contains(s, "【公司】")
}

// Syntax check only. The server does not resolve, fetch or proxy remote media.
func designURL(s string) bool {
	if len(s) > 1024 || !strings.HasPrefix(s, "https://") || strings.ContainsAny(s, "<>\"`{}|^\\") ||
		strings.IndexFunc(s, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil || len(u.Host) > 253 || !dnsDomain.MatchString(u.Host) {
		return false // also excludes ports, IP literals and single labels
	}
	switch strings.ToLower(u.Host[strings.LastIndexByte(u.Host, '.')+1:]) {
	case "localhost", "local", "lan", "internal", "invalid", "test", "onion", "home", "corp", "localdomain", "arpa":
		return false
	}
	value, err := url.PathUnescape(s)
	return err == nil && utf8.ValidString(value) && !strings.Contains(value, "\\") &&
		strings.IndexFunc(value, func(r rune) bool { return !unicode.IsGraphic(r) }) < 0 && designLiteral(value)
}

const maxImageBytes = 240 << 10

type inlineMedia struct {
	index  int
	format string
	data   []byte
}

func decodeMedia(s string, gifOnly bool, left int) (inlineMedia, bool) {
	header, encoded, ok := strings.Cut(s, ",")
	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(left) || strings.ContainsAny(encoded, "\r\n") ||
		gifOnly && header != "data:image/gif;base64" {
		return inlineMedia{}, false
	}
	data, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(data) > left {
		return inlineMedia{}, false
	}
	reader := bytes.NewReader(data)
	var cfg image.Config
	var format string
	switch header {
	case "data:image/jpeg;base64":
		cfg, err = jpeg.DecodeConfig(reader)
		format = "image/jpeg"
	case "data:image/png;base64":
		cfg, err = png.DecodeConfig(reader)
		format = "image/png"
	case "data:image/gif;base64":
		cfg, err = gif.DecodeConfig(reader)
		format = "image/gif"
	default:
		return inlineMedia{}, false
	}
	return inlineMedia{format: format, data: data}, err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= 1920 && cfg.Height <= 1920
}

func blockText(s string, limit int, multiline bool) bool {
	if strings.TrimSpace(s) == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > limit {
		return false
	}
	for _, r := range s {
		if !unicode.IsGraphic(r) && !(multiline && r == '\n') {
			return false
		}
	}
	return true
}

// An omitted design preserves the original plain-text-only flow.
func (d *Design) Valid() bool {
	_, ok := d.check()
	return ok
}

func (d *Design) check() ([]inlineMedia, bool) {
	if d == nil {
		return nil, true
	}
	if themeColors[d.Theme] == "" || len(d.Blocks) > 16 {
		return nil, false
	}
	letters, left := 0, maxImageBytes
	var media []inlineMedia
	for i, b := range d.Blocks {
		source := b.Kind == "image" || b.Kind == "gif" || b.Kind == "video"
		link := b.Kind == "button" || b.Kind == "whatsapp" || b.Kind == "video"
		if source != (b.Src != "") || link != (b.Href != "") || (link && !designURL(b.Href)) ||
			(b.Kind == "whatsapp" && !waLink.MatchString(b.Href)) || !designLiteral(b.Text) {
			return nil, false
		}
		if source && !designURL(b.Src) {
			part, ok := decodeMedia(b.Src, b.Kind == "gif", left)
			if !ok {
				return nil, false
			}
			part.index = i
			left -= len(part.data)
			media = append(media, part)
		}
		switch b.Kind {
		case "letter", "divider":
			if b.Text != "" {
				return nil, false
			}
			if b.Kind == "letter" {
				letters++
			}
		case "text":
			if !blockText(b.Text, 1000, true) {
				return nil, false
			}
		case "heading", "image", "gif", "video", "button", "whatsapp":
			if !blockText(b.Text, 120, false) {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return media, letters == 1
}

// PlainBody is also the encrypted conversation history. Never store inline
// image payloads or personalized unsubscribe tokens in conversation text.
func (m Message) PlainBody() string {
	if m.Design == nil {
		return m.Body
	}
	lines := make([]string, 0, len(m.Design.Blocks))
	for _, b := range m.Design.Blocks {
		switch b.Kind {
		case "letter":
			lines = append(lines, m.Body)
		case "divider":
			lines = append(lines, "---")
		case "button", "whatsapp", "video":
			lines = append(lines, b.Text+"\n"+b.Href)
		case "image", "gif":
			text := b.Text
			if strings.HasPrefix(b.Src, "https://") {
				text += "\n" + b.Src
			}
			lines = append(lines, text)
		default:
			lines = append(lines, b.Text)
		}
	}
	return strings.Join(lines, "\n\n")
}

func mediaID(index int, id string) string {
	return fmt.Sprintf("image-%d-%s@%s", index, id, Domain)
}

func htmlLines(s string) string {
	return strings.ReplaceAll(html.EscapeString(strings.ReplaceAll(s, "\r\n", "\n")), "\n", "<br>")
}

// Only internal, per-delivery tokens can be used on the wire. Never rewrite
// the reviewed design in place: other recipients share it, as does plain text.
type AmandaTracking struct {
	Open   string         `json:"-"`
	Clicks map[int]string `json:"-"`
}

func (AmandaTracking) String() string     { return "AmandaTracking{redacted}" }
func (a AmandaTracking) GoString() string { return a.String() }

const AmandaTrackingNotice = "We measure email opens and link clicks."
const trackingPrefix = u2Origin + "/api/okwhip/ab-tracking?m="

func validTrackingToken(token string) bool {
	if len(token) != 43 {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(raw) == 32
}
func (a AmandaTracking) valid(d *Design) bool {
	if d == nil || !validTrackingToken(a.Open) {
		return false
	}
	for i, token := range a.Clicks {
		if i < 0 || i >= len(d.Blocks) || d.Blocks[i].Href == "" || !validTrackingToken(token) {
			return false
		}
	}
	return true
}

func designHTML(m Message, id, footer string) string {
	var out strings.Builder
	accent := themeColors[m.Design.Theme]
	out.WriteString(`<!DOCTYPE html><html><body style="margin:0;background:#ffffff"><table class="okwhip-letter-v1" role="presentation" align="center" width="100%" cellspacing="0" cellpadding="0" style="max-width:600px;background:#ffffff;table-layout:fixed;border-collapse:collapse">`)
	for i, b := range m.Design.Blocks {
		out.WriteString(`<tr><td style="padding:10px 24px;font:16px/1.55 Arial,sans-serif;overflow-wrap:anywhere;color:#203339">`)
		if m.Tracking != nil && m.Tracking.Clicks[i] != "" {
			b.Href = trackingPrefix + m.Tracking.Clicks[i]
		}
		text := html.EscapeString(b.Text)
		if b.Src != "" {
			src := b.Src
			if strings.HasPrefix(src, "data:") {
				src = "cid:" + mediaID(i, id)
			}
			if b.Kind == "video" {
				fmt.Fprintf(&out, `<a href="%s">`, html.EscapeString(b.Href))
			}
			fmt.Fprintf(&out, `<img src="%s" alt="%s" width="552" style="border:0;display:block;width:100%%;height:auto;max-width:552px">`, html.EscapeString(src), text)
			if b.Kind == "video" {
				out.WriteString(`</a><br>`)
			}
		}
		switch b.Kind {
		case "letter":
			out.WriteString(htmlLines(m.Body))
		case "text":
			out.WriteString(htmlLines(b.Text))
		case "heading":
			fmt.Fprintf(&out, `<strong style="font-size:24px;color:%s">%s</strong>`, accent, text)
		case "divider":
			out.WriteString(`<hr style="border:0;border-top:1px solid #dce4df">`)
		case "button", "video", "whatsapp":
			color := accent
			if b.Kind == "whatsapp" {
				color = "#13764e"
			}
			fmt.Fprintf(&out, `<a href="%s" style="display:inline-block;background:%s;color:#ffffff;padding:12px 20px;border-radius:6px;text-decoration:none">%s</a>`, html.EscapeString(b.Href), color, text)
		}
		out.WriteString(`</td></tr>`)
	}
	if m.Tracking != nil {
		fmt.Fprintf(&out, `<tr><td style="padding:6px 24px;font:12px/1.5 Arial,sans-serif;color:#52665e">`+AmandaTrackingNotice+`<img src="%s" width="1" height="1" alt=""></td></tr>`, trackingPrefix+m.Tracking.Open)
	}
	fmt.Fprintf(&out, `<tr><td style="padding:20px 24px;font:13px/1.6 Arial,sans-serif;color:#52665e">%s<a href="%s">Unsubscribe</a></td></tr></table></body></html>`,
		htmlLines(strings.TrimSuffix(footer, m.UnsubscribeURL)), html.EscapeString(m.UnsubscribeURL))
	return out.String()
}

// Encode all alternatives as 76-column base64. This also bounds total bytes
// across both text parts and the inline images on the SMTP broker stream.
func designPart(w *multipart.Writer, contentType, cid string, data []byte) error {
	h := textproto.MIMEHeader{"Content-Type": {contentType}, "Content-Transfer-Encoding": {"base64"}}
	if cid != "" {
		h.Set("Content-ID", "<"+cid+">")
		h.Set("Content-Disposition", "inline")
	}
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	for len(encoded) > 0 {
		n := min(76, len(encoded))
		if _, err := fmt.Fprintf(part, "%s\r\n", encoded[:n]); err != nil {
			return err
		}
		encoded = encoded[n:]
	}
	return nil
}

// Prefer the HTML alternative. Inline pictures are related only to that
// alternative, not independent attachments on the plain-text version.
func renderDesign(out *bytes.Buffer, m Message, id, footer string) ([]byte, error) {
	images, ok := m.Design.check()
	if !ok {
		return nil, ErrMessage
	}
	alt := multipart.NewWriter(out)
	fmt.Fprintf(out, "MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n", alt.Boundary())
	plain := strings.ReplaceAll(strings.ReplaceAll(m.PlainBody(), "\r\n", "\n")+"\n\n"+footer+"\n", "\n", "\r\n")
	if designPart(alt, "text/plain; charset=utf-8", "", []byte(plain)) != nil {
		return nil, ErrMessage
	}
	rich := alt
	var nested bytes.Buffer
	if len(images) > 0 {
		rich = multipart.NewWriter(&nested)
	}
	if designPart(rich, "text/html; charset=utf-8", "", []byte(designHTML(m, id, footer))) != nil {
		return nil, ErrMessage
	}
	for _, img := range images {
		if designPart(rich, img.format, mediaID(img.index, id), img.data) != nil {
			return nil, ErrMessage
		}
	}
	if rich != alt {
		if rich.Close() != nil {
			return nil, ErrMessage
		}
		kind := fmt.Sprintf(`multipart/related; type="text/html"; boundary="%s"`, rich.Boundary())
		part, err := alt.CreatePart(textproto.MIMEHeader{"Content-Type": {kind}})
		if err != nil {
			return nil, ErrMessage
		}
		if _, err = part.Write(nested.Bytes()); err != nil {
			return nil, ErrMessage
		}
	}
	if alt.Close() != nil {
		return nil, ErrMessage
	}
	return out.Bytes(), nil
}
