package abtracking

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRenderVariantBTracksOnlyWholesale(t *testing.T) {
	const unsubscribe = `<a HREF="https://console.example.invalid/api/okwhip/unsubscribe?token=fixed">Unsubscribe</a>`
	const image = `<img src="https://www.example.invalid/culinary.jpg">`
	const caption = `<a href='https://example.invalid/other'>Another link</a>`
	wholesale := `<a href="` + WholesaleURL + `">` + WholesaleURL + `</a>`
	source := `<BODY>` + image + caption + wholesale + unsubscribe + `</BODY>`
	links := Links{Open: "https://console.example.invalid" + PublicPath + "?token=open",
		Click: "https://console.example.invalid" + PublicPath + "?token=click"}
	out, err := RenderVariantB(source, links)
	if err != nil {
		t.Fatal(err)
	}
	for _, preserved := range []string{unsubscribe, image, caption, ">" + WholesaleURL + "</a>"} {
		if !strings.Contains(out, preserved) {
			t.Fatalf("changed approved content %q", preserved)
		}
	}
	if strings.Count(out, links.Open) != 1 || strings.Count(out, links.Click) != 1 ||
		!strings.Contains(out, `href="`+links.Click+`"`) || strings.Contains(out, `href="`+WholesaleURL+`"`) ||
		!strings.Contains(out, `src="`+links.Open+`"`) || !strings.Contains(out, `/></BODY>`) {
		t.Fatalf("incorrect tracking markup: %s", out)
	}
	for _, invalid := range []string{unsubscribe, wholesale + wholesale, `<script>` + wholesale + `</script>`} {
		if out, err := RenderVariantB(invalid, links); err == nil || out != "" {
			t.Fatal("expected exactly one visible wholesale anchor")
		}
	}
}

func TestPublicTrackingResponses(t *testing.T) {
	open, _ := newToken()
	click, _ := newToken()
	outage, _ := newToken()
	for _, tc := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, PublicPath + "?token=" + open, http.StatusOK},
		{http.MethodGet, PublicPath + "?token=" + click, http.StatusFound},
		{http.MethodGet, PublicPath + "?token=" + outage, http.StatusServiceUnavailable},
		{http.MethodGet, PublicPath + "?token=incorrect", http.StatusNotFound},
		{http.MethodGet, PublicPath + "?token=" + click + "&extra=1", http.StatusNotFound},
		{http.MethodPost, PublicPath + "?token=" + click, http.StatusNotFound},
		{http.MethodGet, PublicPath + "/extra?token=" + click, http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, tc.path, nil)
		serve(w, r, func(_ context.Context, token string) (string, error) {
			switch token {
			case open:
				return "open", nil
			case click:
				return "click", nil
			case outage:
				return "", errors.New("synthetic database outage")
			default:
				return "", nil
			}
		})
		if w.Code != tc.status {
			t.Fatalf("%s status=%d want %d", tc.method, w.Code, tc.status)
		}
		h := w.Header()
		if w.Code == http.StatusOK {
			img, err := png.Decode(bytes.NewReader(w.Body.Bytes()))
			if err != nil || img.Bounds().Dx() != 1 || img.Bounds().Dy() != 1 || h.Get("Content-Type") != "image/png" {
				t.Fatal("expected a one-pixel PNG", err)
			}
		}
		location := h.Get("Location")
		if (w.Code == http.StatusFound && location != WholesaleURL) || (w.Code != http.StatusFound && location != "") {
			t.Fatalf("unexpected location %q", location)
		}
		if h.Get("Set-Cookie") != "" {
			t.Fatal("public tracker uses a session cookie")
		}
		if h.Get("Cache-Control") != "no-store" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Fatal("privacy response headers missing")
		}
	}
}
