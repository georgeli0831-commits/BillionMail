// Okwhip modification, 2026-11-28: atomic, seven-day API-key scoped deduplication.
package okwhip

import (
	"context"
	"time"
)

type QueueMessage struct {
	APIID          int
	GroupID        int
	KeyFingerprint string
	Recipient      string
	Addresser      string
	Attribs        map[string]string
	ExternalID     string
	MessageID      string
	Now            time.Time
}

type QueueTransaction interface {
	Find(string, string, time.Time) (Identifiers, bool, error)
	Insert(QueueMessage) (Identifiers, error)
	Remember(string, string, Identifiers, time.Time) error
}

type QueueStore interface {
	Find(context.Context, string, string, time.Time) (Identifiers, bool, error)
	// All transactions for the same key/ID must serialize across processes.
	WithKey(context.Context, string, string, func(QueueTransaction) error) error
}

func Enqueue(ctx context.Context, store QueueStore, message QueueMessage) (ids Identifiers, duplicate bool, err error) {
	if err = ValidateExternalID(message.ExternalID, false); err != nil {
		return
	}
	err = store.WithKey(ctx, message.KeyFingerprint, message.ExternalID, func(tx QueueTransaction) error {
		if message.ExternalID != "" {
			var found bool
			var lookupErr error
			ids, found, lookupErr = tx.Find(message.KeyFingerprint, message.ExternalID, message.Now.Add(-IdempotencyWindow))
			if lookupErr != nil {
				return lookupErr
			}
			if found {
				duplicate = true
				return nil
			}
		}
		var insertErr error
		ids, insertErr = tx.Insert(message)
		if insertErr != nil {
			return insertErr
		}
		if message.ExternalID != "" {
			return tx.Remember(message.KeyFingerprint, message.ExternalID, ids, message.Now)
		}
		return nil
	})
	// An uncertain commit is never represented as accepted and is never requeued here.
	if err != nil {
		return Identifiers{}, false, err
	}
	return
}
