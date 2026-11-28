package unsubscribe

import (
	"context"
	"net"
	"net/netip"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func remoteIP(remoteAddr string) (string, error) {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || ip.Zone() != "" {
		return "", &ValidationError{"actual remote IP is required"}
	}
	return ip.Unmap().String(), nil
}

func manualLimitsTx(ctx context.Context, tx gdb.TX, ip, email string, now time.Time) error {
	for _, limit := range []struct {
		kind, value  string
		seconds, max int
	}{
		{"ip", ip, 60, 10}, {"email", email, 86400, 5},
	} {
		start := now.Unix() / int64(limit.seconds) * int64(limit.seconds)
		row, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_unsubscribe_limits
 (key_hash,bucket_seconds,window_start,attempts,created_at,updated_at) VALUES (?,?,?,1,?,?)
 ON CONFLICT(key_hash,bucket_seconds,window_start) DO UPDATE
 SET attempts=okwhip_unsubscribe_limits.attempts+1,updated_at=EXCLUDED.updated_at RETURNING attempts`,
			hash(limit.kind+":"+limit.value), limit.seconds, start, now.Unix(), now.Unix())
		if err != nil {
			return err
		}
		if row["attempts"].Int() > limit.max {
			return &RateLimitError{}
		}
	}
	return nil
}
