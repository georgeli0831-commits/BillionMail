// Package acquisitionconsole adapts the same acquisition snapshot for owner UI
// and explicitly scoped MCP clients. Identity transfer is owner UI only.
package acquisitionconsole

import (
	"billionmail-core/internal/service/okwhip/whatsappacquire"
	"billionmail-core/internal/service/okwhip/whatsapptransfer"
)

type StartArgs struct {
	Input          whatsappacquire.StartInput `json:"input"`
	Limit          int                        `json:"limit"`
	IdempotencyKey string                     `json:"idempotency_key"`
}
type GetArgs struct {
	RunID string `json:"run_id"`
}
type ResultsArgs struct {
	RunID  string `json:"run_id"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}
type TransferArgs struct {
	Input          whatsapptransfer.Input `json:"input"`
	IdempotencyKey string                 `json:"idempotency_key"`
}
