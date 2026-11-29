package sourcingweb

import (
	"context"
	"errors"
	"mime"
	"net/url"
	"time"
	"unicode/utf8"
)

type robotsEntry struct {
	rules []robotRule
	err   error
	until time.Time
	ready chan struct{}
}

func origin(u *url.URL) string { return "https://" + u.Host }

func (f *Fetcher) allowed(ctx context.Context, u *url.URL) error {
	rules, err := f.rulesFor(ctx, u)
	if err != nil {
		return err
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" || u.ForceQuery {
		path += "?" + u.RawQuery
	}
	if !robotsAllow(rules, path) {
		return ErrRobotsDenied
	}
	return nil
}

func (f *Fetcher) rulesFor(ctx context.Context, u *url.URL) ([]robotRule, error) {
	key := origin(u)
	for {
		f.mu.Lock()
		entry, exists := f.robots[key]
		if exists && entry.ready != nil {
			ready := entry.ready
			f.mu.Unlock()
			select {
			case <-ready:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if exists && time.Now().Before(entry.until) {
			f.mu.Unlock()
			return entry.rules, entry.err
		}
		if len(f.robots) >= maxOrigins && !exists {
			var oldestKey string
			var oldest time.Time
			for other, e := range f.robots {
				if e.ready == nil && (oldestKey == "" || e.until.Before(oldest)) {
					oldestKey, oldest = other, e.until
				}
			}
			if oldestKey == "" {
				f.mu.Unlock()
				return nil, ErrRateLimit
			}
			delete(f.robots, oldestKey)
		}
		entry = &robotsEntry{ready: make(chan struct{})}
		f.robots[key] = entry
		f.mu.Unlock()
		rules, err := f.loadRobots(ctx, u)
		ttl := f.options.RobotsTTL
		if err != nil {
			ttl = time.Minute
		}
		f.mu.Lock()
		entry.rules, entry.err, entry.until = rules, err, time.Now().Add(ttl)
		close(entry.ready)
		entry.ready = nil
		var refused *requestBudgetError
		if ctx.Err() != nil || errors.As(err, &refused) {
			delete(f.robots, key)
		}
		f.mu.Unlock()
		return rules, err
	}
}

func (f *Fetcher) loadRobots(ctx context.Context, page *url.URL) ([]robotRule, error) {
	u, _ := parseURL(origin(page) + "/robots.txt")
	for hops := 0; ; hops++ {
		response, body, err := f.get(ctx, u, MaxRobotsBytes)
		if err != nil {
			var refused *requestBudgetError
			if errors.As(err, &refused) {
				return nil, err
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, ErrRobotsUnknown
		}
		if redirect(response.StatusCode) {
			if hops >= maxRedirects {
				return nil, ErrRobotsUnknown
			}
			u, err = nextURL(u, response)
			if err != nil {
				return nil, ErrRobotsUnknown
			}
			continue
		}
		if response.StatusCode == 404 || response.StatusCode == 410 {
			return nil, nil
		}
		if response.StatusCode == 401 || response.StatusCode == 403 {
			return nil, ErrRobotsDenied
		}
		if response.StatusCode != 200 {
			return nil, ErrRobotsUnknown
		}
		media, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
		if err != nil || media != "text/plain" || !utf8.Valid(body) {
			return nil, ErrRobotsUnknown
		}
		return parseRobots(body)
	}
}
