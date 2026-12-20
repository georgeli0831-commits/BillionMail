package outreachsmtp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"testing"
)

const (
	contactLink = "https://wa.me/12025550108?text=Hello%20there%21"
	filmLink    = "https://media.example.com/kitchen?lang=en&mode=short"
)

func picture(t *testing.T, format string, width int) string {
	t.Helper()
	var b bytes.Buffer
	bitmap := image.NewPaletted(image.Rect(0, 0, width, 2), color.Palette{color.Black, color.White})
	var err error
	switch format {
	case "gif":
		err = gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{bitmap, bitmap}, Delay: []int{10, 20}})
	case "jpeg":
		err = jpeg.Encode(&b, bitmap, nil)
	case "png":
		err = png.Encode(&b, bitmap)
	default:
		t.Fatal("test format")
	}
	if err != nil {
		t.Fatal(err)
	}
	return "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func imageLetter(blocks ...DesignBlock) *Design {
	return &Design{Theme: "forest", Blocks: append([]DesignBlock{{Kind: "letter"}}, blocks...)}
}

func TestAmandaDesignValidation(t *testing.T) {
	png := picture(t, "png", 1)
	gif := picture(t, "gif", 1)
	jpeg := picture(t, "jpeg", 1920)
	for _, src := range []string{png, gif, jpeg, "https://media.example.com/menu.webp?lang=en#top"} {
		if !imageLetter(DesignBlock{Kind: "image", Text: "Menu", Src: src}).Valid() {
			t.Fatal("valid photo")
		}
	}
	for _, link := range []string{"https://example.com", "https://assets.ex-ample.org/%E5%9B%BE?q=1&tag=2#place", "https://wa.me/12025550108", contactLink} {
		if !designURL(link) {
			t.Fatal(link)
		}
	}
	for _, link := range []string{
		"", "http://example.com", "javascript:void(0)", "https://example.com:443/x", "https://user@ex.org", "https://localhost/x", "https://127.0.0.1/x",
		"https://[::1]/x", "https://host.internal/x", "https://example.org\\@other.com", "https://example.org/%0Afoo", "https://example.org/%FF",
		"https://example.org/?a=%0", "https://example.org/?a=%7B%7Bname%7D%7D", "https://example.org/\"hello", "https://example.com/" + strings.Repeat("a", 1024),
	} {
		if designURL(link) || imageLetter(DesignBlock{Kind: "button", Text: "Contact", Href: link}).Valid() {
			t.Fatal(link)
		}
	}
	for _, link := range []string{"https://wa.me/012345678", "https://wa.me/12345", "https://wa.me/+12025550108", "https://wa.me/12025550108?text=abc&other=1", contactLink + "#test", "https://wa.me.other.org/12025550108"} {
		if imageLetter(DesignBlock{Kind: "whatsapp", Text: "Contact", Href: link}).Valid() {
			t.Fatal(link)
		}
	}
	many := imageLetter()
	for range 15 {
		many.Blocks = append(many.Blocks, DesignBlock{Kind: "divider"})
	}
	if !many.Valid() {
		t.Fatal("failed to accept 16 blocks")
	}
	many.Blocks = append(many.Blocks, DesignBlock{Kind: "divider"})
	if many.Valid() || (&Design{Theme: "forest"}).Valid() || (&Design{Theme: "custom", Blocks: []DesignBlock{{Kind: "letter"}}}).Valid() {
		t.Fatal("unsupported layout")
	}
	never := func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("bad layout reached broker")
		return nil, nil
	}
	m := amandaFixture(t)
	for _, b := range []DesignBlock{
		{Kind: "letter"}, {Kind: "html", Text: "Hi"}, {Kind: "heading", Text: "A\nB"}, {Kind: "text", Text: "Hello {{contact}}"},
		{Kind: "text", Text: "【公司】"}, {Kind: "heading", Text: strings.Repeat("文", 121)}, {Kind: "text", Text: strings.Repeat("x", 1001)},
		{Kind: "divider", Text: "hidden"}, {Kind: "text", Text: "hello", Href: filmLink}, {Kind: "button", Text: "Watch"},
		{Kind: "video", Text: "Watch", Href: filmLink}, {Kind: "image", Text: "Menu", Src: png, Href: filmLink},
		{Kind: "image", Text: "Menu", Src: "data:image/svg+xml;base64,PHN2Zy8+"}, {Kind: "gif", Text: "Menu", Src: png},
		{Kind: "image", Text: "Menu", Src: strings.Replace(png, "png", "jpeg", 1)}, {Kind: "gif", Text: "Menu", Src: gif + "\n"},
		{Kind: "image", Text: "Menu", Src: picture(t, "jpeg", 1921)}, {Kind: "image", Text: "Menu", Src: "cid:malicious"},
	} {
		m.Design = imageLetter(b)
		if m.Design.Valid() || SendAmanda(context.Background(), never, m) != ErrMessage {
			t.Fatalf("unsafe block %q", b.Kind)
		}
	}
	m.Design = imageLetter()
	if _, err := render(m); err != ErrMessage {
		t.Fatal("non-Amanda route accepted design")
	}
	m.InReplyTo = "<a@example.com>"
	m.References = m.InReplyTo
	if _, err := renderEnvelope(m, true); err != ErrMessage {
		t.Fatal("reply accepted a marketing layout")
	}
}

func partReader(t *testing.T, s, expected string, b io.Reader) *multipart.Reader {
	t.Helper()
	kind, p, err := mime.ParseMediaType(s)
	if err != nil || kind != expected || p["boundary"] == "" {
		t.Fatalf("expected %s", expected)
	}
	return multipart.NewReader(b, p["boundary"])
}
func readDesignPart(t *testing.T, r *multipart.Reader, kind string) (string, string) {
	t.Helper()
	p, err := r.NextPart()
	if err != nil || p.Header.Get("Content-Type") != kind || p.Header.Get("Content-Transfer-Encoding") != "base64" {
		t.Fatalf("expected %s", kind)
	}
	data, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(kind, "image/") && p.Header.Get("Content-Disposition") != "inline" {
		t.Fatal("not inline")
	}
	return string(data), p.Header.Get("Content-ID")
}

func TestAmandaDesignMultipart(t *testing.T) {
	for _, inline := range []bool{false, true} {
		m := amandaFixture(t)
		m.Body = "Dear Alice & Bob,\n\n<em>For Bridge</em>"
		src := "https://media.example.com/preview.jpg"
		if inline {
			src = picture(t, "gif", 2)
		}
		m.Design = &Design{Theme: "navy", Blocks: []DesignBlock{
			{Kind: "heading", Text: "<Special>"}, {Kind: "letter"}, {Kind: "divider"},
			{Kind: "text", Text: "First\nSecond"}, {Kind: "gif", Text: "Product", Src: src},
			{Kind: "video", Text: "Watch demo", Src: src, Href: filmLink}, {Kind: "button", Text: "View catalog", Href: filmLink},
			{Kind: "whatsapp", Text: "Chat via WhatsApp", Href: contactLink},
		}}
		cert, roots := fixtureCertificate(t, "smtp.qiye.aliyun.com")
		wire := make(chan []byte, 1)
		dial := func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			go func() { wire <- amandaTLSSink(server, cert, false) }()
			return client, nil
		}
		if err := sendAmanda(context.Background(), dial, m, roots); err != nil {
			t.Fatal(err)
		}
		msg, err := mail.ReadMessage(bytes.NewReader(<-wire))
		if err != nil || msg.Header.Get("List-Unsubscribe") != "<"+m.UnsubscribeURL+">" || msg.Header.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" ||
			msg.Header.Get("Message-Id") != "<"+m.Reference+"@"+Domain+">" || msg.Header.Get("Bcc") != "" {
			t.Fatal("envelope changed")
		}
		alt := partReader(t, msg.Header.Get("Content-Type"), "multipart/alternative", msg.Body)
		plain, _ := readDesignPart(t, alt, "text/plain; charset=utf-8")
		if strings.ReplaceAll(plain, "\r\n", "\n") != m.PlainBody()+"\n\n"+AmandaFooter(m.UnsubscribeURL)+"\n" ||
			!strings.Contains(plain, contactLink) || !strings.Contains(plain, filmLink) || strings.Contains(plain, "data:image") {
			t.Fatal("wrong plaintext or unsafe fallback")
		}
		rich := alt
		if inline {
			p, err := alt.NextPart()
			if err != nil {
				t.Fatal(err)
			}
			rich = partReader(t, p.Header.Get("Content-Type"), "multipart/related", p)
		}
		html, _ := readDesignPart(t, rich, "text/html; charset=utf-8")
		for _, fragment := range []string{"&lt;Special&gt;", "Dear Alice &amp; Bob,", "&lt;em&gt;For Bridge&lt;/em&gt;", "First<br>Second", "?lang=en&amp;mode=short",
			`href="` + contactLink + `"`, AmandaCompany, AmandaPostal, "For culinary use only · 21+", "Do not inhale.", "#234675", "#13764e", `href="` + m.UnsubscribeURL + `"`} {
			if !strings.Contains(html, fragment) {
				t.Fatalf("missing %s", fragment)
			}
		}
		if strings.Contains(html, "<em>") || strings.Contains(html, "data:image") || strings.Count(html, m.UnsubscribeURL) != 1 {
			t.Fatal("unescaped text, data URI or duplicated unsubscribe")
		}
		if inline {
			for _, idx := range []int{4, 5} {
				data, cid := readDesignPart(t, rich, "image/gif")
				id := mediaID(idx, m.Reference)
				if "data:image/gif;base64,"+base64.StdEncoding.EncodeToString([]byte(data)) != src ||
					cid != "<"+id+">" || !strings.Contains(html, `src="cid:`+id+`"`) {
					t.Fatal("CID mismatch")
				}
			}
			if _, err := rich.NextPart(); err != io.EOF {
				t.Fatal("extra image")
			}
		} else if !strings.Contains(html, `src="`+src+`"`) {
			t.Fatal("external media omitted")
		}
		if _, err := alt.NextPart(); err != io.EOF {
			t.Fatal("extra alternative")
		}
	}
}

// A PNG comment extends the tiny fixture to exactly the inline budget.
func TestAmandaDesignInlineBudget(t *testing.T) {
	_, raw, _ := strings.Cut(picture(t, "png", 2), ",")
	base, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("x"), maxImageBytes-len(base)-12)
	copy(payload, []byte("Comment\x00"))
	chunk := append([]byte("tEXt"), payload...)
	full := binary.BigEndian.AppendUint32(bytes.Clone(base[:len(base)-12]), uint32(len(payload)))
	full = append(full, chunk...)
	full = binary.BigEndian.AppendUint32(full, crc32.ChecksumIEEE(chunk))
	full = append(full, base[len(base)-12:]...)
	if _, err := png.Decode(bytes.NewReader(full)); err != nil || len(full) != maxImageBytes {
		t.Fatal("bad PNG fixture")
	}
	m := amandaFixture(t)
	m.Design = imageLetter(DesignBlock{Kind: "image", Text: "Display", Src: "data:image/png;base64," + base64.StdEncoding.EncodeToString(full)})
	m.Body = strings.Repeat("&", 32000)
	for range 14 {
		m.Design.Blocks = append(m.Design.Blocks, DesignBlock{Kind: "video", Text: strings.Repeat("&", 120), Src: "https://media.example.com/?" + strings.Repeat("&", 990), Href: "https://media.example.com/?" + strings.Repeat("&", 990)})
	}
	wire, err := renderEnvelope(m, true)
	if err != nil || len(wire) >= 980<<10 {
		t.Fatalf("fixture exceeds broker stream headroom: %d %v", len(wire), err)
	}
	m.Design.Blocks[2] = m.Design.Blocks[1]
	if m.Design.Valid() {
		t.Fatal("duplicate media bypassed total budget")
	}
	m.Design.Blocks[2].Src = picture(t, "png", 2)
	if m.Design.Valid() {
		t.Fatal("aggregate inline budget ignored")
	}
}
