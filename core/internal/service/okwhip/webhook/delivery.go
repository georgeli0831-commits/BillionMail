package webhook

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"
)

type deliveryStore interface {
	WithDueOutbox(context.Context, time.Time, func(context.Context, Outbox) (DeliveryResult, error)) (bool, error)
}

type deliveryWorker struct {
	store  deliveryStore
	sender httpSender
	cfg    Config
	now    func() time.Time
	jitter func(time.Duration) time.Duration
}

func (w *deliveryWorker) deliverNext(ctx context.Context) (bool, error) {
	if !w.cfg.enabled {
		return false, nil
	}
	return w.store.WithDueOutbox(ctx, w.now().UTC(), func(ctx context.Context, row Outbox) (DeliveryResult, error) {
		now := w.now().UTC()
		deadline := row.CreatedAt.Add(24 * time.Hour)
		result := DeliveryResult{Status: "dead", Attempts: row.Attempts, NextAttemptAt: now, LastError: "retry window expired"}
		if !now.Before(deadline) {
			return result, nil
		}
		attemptCtx, cancel := context.WithTimeout(ctx, postTimeout)
		defer cancel()
		req, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, w.cfg.endpoint.String(), bytes.NewReader(row.BodyUTF8))
		if err != nil {
			return DeliveryResult{}, errors.New("BM2: request construction failed")
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		req.Header.Set("X-Okwhip-Event-Id", row.EventID)
		req.Header.Set("X-Okwhip-Signature", signature(w.cfg.secret, row.BodyUTF8, now.Unix()))
		req.Close = true
		response, sendErr := w.sender.Do(req)
		if response != nil {
			// Acknowledgment depends on headers only. Never read/drain a peer body.
			if response.Body != nil {
				_ = response.Body.Close()
			}
		}
		if ctx.Err() != nil {
			return DeliveryResult{}, ctx.Err()
		}
		result.Attempts++
		now = w.now().UTC()
		if sendErr == nil && response != nil && response.StatusCode >= 200 && response.StatusCode < 300 {
			result.Status, result.LastError, result.DeliveredAt = "delivered", "", &now
			return result, nil
		}
		result.LastError = safeDeliveryError(sendErr, response)
		if !now.Before(deadline) {
			return result, nil
		}
		result.Status = "pending"
		result.NextAttemptAt = now.Add(w.jitter(retryDelay(result.Attempts)))
		if result.NextAttemptAt.After(deadline) {
			result.NextAttemptAt = deadline
		}
		return result, nil
	})
}

func safeDeliveryError(err error, response *http.Response) string {
	if err != nil {
		var networkError net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &networkError) && networkError.Timeout() {
			return "request timeout"
		}
		return "request failed"
	}
	if response != nil {
		return "HTTP status " + strconv.Itoa(response.StatusCode)
	}
	return "empty response"
}

func retryDelay(attempts int) time.Duration {
	delay := time.Minute
	for i := 1; i < attempts && delay < time.Hour; i++ {
		delay *= 2
	}
	if delay > time.Hour {
		return time.Hour
	}
	return delay
}

func boundedJitter(delay time.Duration) time.Duration {
	var data [8]byte
	if _, err := rand.Read(data[:]); err != nil {
		return delay
	}
	factor := 0.9 + float64(binary.LittleEndian.Uint64(data[:])%2001)/10000
	value := time.Duration(float64(delay) * factor)
	if value > time.Hour {
		return time.Hour
	}
	return value
}
