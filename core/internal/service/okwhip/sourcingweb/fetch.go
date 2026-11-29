package sourcingweb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
)

// Fetch returns source text only. Caller data never goes to an upstream proxy,
// model endpoint, search provider, cookies or Authorization header.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string) (Page, error) {
	return f.FetchBudget(ctx, rawURL, nil)
}

// FetchBudget reserves one HTTP attempt through a trusted server-side callback
// before each robots, page or redirect request. The callback cannot relax URL,
// address, TLS, robots or size checks. It must honor its context and return fast.
func (f *Fetcher) FetchBudget(ctx context.Context, rawURL string, beforeRequest func(context.Context) error) (Page, error) {
	if f == nil || f.client == nil {
		return Page{}, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, f.options.Timeout)
	defer cancel()
	if beforeRequest != nil {
		ctx = context.WithValue(ctx, budgetContextKey{}, beforeRequest)
	}
	u, err := parseURL(rawURL)
	if err != nil {
		return Page{}, err
	}
	if err = f.acquire(ctx); err != nil {
		return Page{}, err
	}
	defer func() { <-f.sem }()
	for hops := 0; ; hops++ {
		if err = f.allowed(ctx, u); err != nil {
			return Page{}, err
		}
		response, body, err := f.get(ctx, u, MaxPageBytes)
		if err != nil {
			return Page{}, err
		}
		if redirect(response.StatusCode) {
			if hops >= maxRedirects {
				return Page{}, ErrRedirectLimit
			}
			u, err = nextURL(u, response)
			if err != nil {
				return Page{}, err
			}
			continue
		}
		if response.StatusCode != 200 {
			return Page{}, ErrUnavailable
		}
		media, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
		if err != nil || media != "text/html" && media != "text/plain" {
			return Page{}, ErrContentType
		}
		reader, err := charset.NewReader(bytes.NewReader(body), response.Header.Get("Content-Type"))
		if err != nil {
			return Page{}, ErrContentType
		}
		converted, err := io.ReadAll(io.LimitReader(reader, MaxPageBytes+1))
		if err != nil {
			return Page{}, ErrContentType
		}
		if len(converted) > MaxPageBytes {
			return Page{}, ErrBodyLimit
		}
		if !utf8.Valid(converted) {
			return Page{}, ErrContentType
		}
		text := string(converted)
		if media == "text/html" {
			text, err = htmlText(ctx, converted)
			if err != nil {
				return Page{}, err
			}
		}
		text = strings.Join(strings.Fields(text), " ")
		if ctx.Err() != nil {
			return Page{}, ctx.Err()
		}
		digest := sha256.Sum256([]byte(text))
		return Page{SourceURL: u.String(), RetrievedAt: time.Now().Unix(), Text: text, ContentHash: hex.EncodeToString(digest[:]), ContentType: media}, nil
	}
}
