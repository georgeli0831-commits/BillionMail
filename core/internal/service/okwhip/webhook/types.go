// Okwhip modification, 2026-11-29: immutable BM2 source and delivery records.
package webhook

import (
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

type Store struct{ DB gdb.DB }

func NewStore(db gdb.DB) *Store { return &Store{DB: db} }

type APIRef struct {
	LogID, APITemplateID, GroupID int64
	MessageID, Recipient          string
	ExternalID                    *string
}

type DeliveryObservation struct {
	QueueID, Status, Recipient, DSNStatus, Diagnostic string
	OccurredAt                                        time.Time
}

type MessageMapping struct{ QueueID, MessageID string }

type DSN struct {
	Status     string `json:"status"`
	Diagnostic string `json:"diagnostic"`
}

type Payload struct {
	Schema        int     `json:"schema"`
	EventID       string  `json:"event_id"`
	Type          string  `json:"type"`
	OccurredAt    string  `json:"occurred_at"`
	LogID         *int64  `json:"log_id"`
	MessageID     *string `json:"message_id"`
	ExternalID    *string `json:"external_id"`
	Recipient     string  `json:"recipient"`
	DSN           *DSN    `json:"dsn"`
	Reason        *string `json:"reason"`
	APITemplateID *int64  `json:"api_template_id,omitempty"`
	GroupID       *int64  `json:"group_id,omitempty"`
}

type Outbox struct {
	ID                       int64
	EventID, DedupeKey, Type string
	BodyUTF8                 []byte
	Attempts                 int
	CreatedAt, NextAttemptAt time.Time
}

type DeliveryResult struct {
	Status        string
	Attempts      int
	NextAttemptAt time.Time
	LastError     string
	DeliveredAt   *time.Time
}

type Metrics struct {
	Pending, Unresolved, Expired, Dead int64
}

func bounded(value string, max int) string {
	runes := []rune(value)
	if len(runes) > max {
		return string(runes[:max])
	}
	return value
}

func batchLimit(limit int) int {
	if limit < 1 || limit > 1000 {
		return 100
	}
	return limit
}
