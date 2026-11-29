// Package whatsappconsole is the shared strict UI/MCP adapter for the manual workspace.
package whatsappconsole

import "billionmail-core/internal/service/okwhip/whatsapp"

type EmptyArgs struct{}
type IDArgs struct {
	ID int64 `json:"id"`
}
type PageArgs struct {
	ID     int64 `json:"id"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}
type TasksArgs struct {
	ID     int64  `json:"id"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
	Status string `json:"status"`
}
type CreateArgs struct {
	Identity       whatsapp.IdentityInput `json:"identity"`
	IdempotencyKey string                 `json:"idempotency_key"`
}
type ProfileArgs struct {
	ID             int64                 `json:"id"`
	Version        int                   `json:"version"`
	Profile        whatsapp.ProfileInput `json:"profile"`
	IdempotencyKey string                `json:"idempotency_key"`
}
type ConsentArgs struct {
	ID             int64                 `json:"id"`
	Version        int                   `json:"version"`
	Consent        whatsapp.ConsentInput `json:"consent"`
	IdempotencyKey string                `json:"idempotency_key"`
}
type BlockArgs struct {
	ID             int64  `json:"id"`
	Version        int    `json:"version"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotency_key"`
}
type NoteArgs struct {
	ID             int64              `json:"id"`
	Version        int                `json:"version"`
	Note           whatsapp.NoteInput `json:"note"`
	IdempotencyKey string             `json:"idempotency_key"`
}
type DraftArgs struct {
	ID             int64               `json:"id"`
	Version        int                 `json:"version"`
	Draft          whatsapp.DraftInput `json:"draft"`
	IdempotencyKey string              `json:"idempotency_key"`
}
type TaskArgs struct {
	ID             int64              `json:"id"`
	Version        int                `json:"version"`
	Task           whatsapp.TaskInput `json:"task"`
	IdempotencyKey string             `json:"idempotency_key"`
}
type CompleteArgs struct {
	ID             int64  `json:"id"`
	Version        int    `json:"version"`
	TaskID         int64  `json:"task_id"`
	TaskVersion    int    `json:"task_version"`
	IdempotencyKey string `json:"idempotency_key"`
}
