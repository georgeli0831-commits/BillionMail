// Package sourcingweb fetches public source evidence without vendor proxies.
// It does not search, approve contacts, persist results, or send mail.
package sourcingweb

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	UserAgent      = "OkwhipSourcingBot/1.0 (public company evidence research)"
	productToken   = "OkwhipSourcingBot"
	MaxPageBytes   = 1 << 20
	MaxRobotsBytes = 64 << 10
	maxRedirects   = 3
	maxOrigins     = 256
)

var (
	ErrURL           = errors.New("source URL is not an allowed public HTTPS URL")
	ErrAddress       = errors.New("source address is not public")
	ErrUnavailable   = errors.New("source request unavailable")
	ErrRobotsDenied  = errors.New("source denied by robots policy")
	ErrRobotsUnknown = errors.New("source robots policy unavailable")
	ErrBodyLimit     = errors.New("source response exceeds size limit")
	ErrRedirectLimit = errors.New("source redirect limit exceeded")
	ErrContentType   = errors.New("source is not a supported text document")
	ErrRateLimit     = errors.New("source domain rate capacity exceeded")
)

type Options struct {
	Timeout       time.Duration
	MinInterval   time.Duration
	RobotsTTL     time.Duration
	MaxConcurrent int
}

type Page struct {
	SourceURL   string `json:"source_url"`
	RetrievedAt int64  `json:"retrieved_at"`
	Text        string `json:"text"`
	ContentHash string `json:"content_hash"`
	ContentType string `json:"content_type"`
}

type Fetcher struct {
	options Options
	client  *http.Client
	sem     chan struct{}
	mu      sync.Mutex
	robots  map[string]*robotsEntry
	next    map[string]time.Time
}

func defaults(o Options) (Options, error) {
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	if o.MinInterval == 0 {
		o.MinInterval = time.Second
	}
	if o.RobotsTTL == 0 {
		o.RobotsTTL = time.Hour
	}
	if o.MaxConcurrent == 0 {
		o.MaxConcurrent = 4
	}
	if o.Timeout <= 0 || o.Timeout > 10*time.Second || o.MinInterval < time.Second || o.MinInterval > time.Minute || o.RobotsTTL < time.Minute || o.RobotsTTL > 24*time.Hour || o.MaxConcurrent < 1 || o.MaxConcurrent > 8 {
		return o, errors.New("invalid bounded source fetch options")
	}
	return o, nil
}

// New exposes no resolver, transport, proxy, TLS or private-address bypass.
// Reuse one Fetcher per process so its domain throttle is shared across runs.
func New(options Options) (*Fetcher, error) {
	o, err := defaults(options)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: -1}
	return newFetcher(o, net.DefaultResolver, dialer.DialContext, nil), nil
}

func (f *Fetcher) acquire(ctx context.Context) error {
	select {
	case f.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
