package bulkmail

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

const maxSendIndex = 50000

// Shared history rules stay in historyMatchesSQL. Unlike preflight, the
// informational index also covers manual HTTPS tests with a stored envelope.
// Project only the To addresses, never the payload, from the dispatch ledger.
const sendIndexSQL = `SELECT recipient, MAX(last_sent_at) AS sent_at,
    BOOL_OR(pending_or_unknown) AS pending FROM (
 WITH targets(recipient) AS (
    SELECT email FROM okwhip_outreach_deliveries WHERE state<>'rejected'
    UNION SELECT LOWER(BTRIM(recipient,E' \t\n\r\f\013')) FROM recipient_info
    UNION SELECT LOWER(BTRIM(recipient,E' \t\n\r\f\013')) FROM api_mail_logs
 ` + historyMatchesSQL + `
 UNION ALL
 SELECT LOWER(BTRIM(t.address)), 'manual_test',
    CASE WHEN d.state='accepted' AND BTRIM(d.provider_id)<>'' AND d.updated_at>0 THEN d.updated_at ELSE 0 END,
    NOT (d.state='accepted' AND BTRIM(d.provider_id)<>'' AND d.updated_at>0)
 FROM okwhip_mail_https_dispatch d
 CROSS JOIN LATERAL jsonb_array_elements_text(convert_from(d.payload,'UTF8')::jsonb->'to') AS t(address)
 WHERE d.dispatch_key LIKE 'manual-test:%' AND d.state IN ('accepted','sending','unknown') AND d.payload IS NOT NULL
 ) evidence WHERE recipient IS NOT NULL AND recipient<>'' GROUP BY recipient LIMIT ?`

type SendIndexRow struct {
	Key     string `json:"key"`
	SentAt  int64  `json:"sent_at"`
	Pending bool   `json:"pending"`
}

type SendIndexData struct {
	Salt string         `json:"salt"`
	Rows []SendIndexRow `json:"rows"`
}

var errSendIndex = errors.New("send history unavailable")

// SendIndex contains no import data and has no recipient input. The caller
// must authorize the owner before requesting the account-wide snapshot.
func SendIndex(ctx context.Context, db gdb.DB) (SendIndexData, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := db.GetAll(ctx, sendIndexSQL, maxSendIndex+1)
	if err != nil || len(rows) > maxSendIndex {
		return SendIndexData{}, errSendIndex
	}
	var salt [16]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return SendIndexData{}, errSendIndex
	}
	data := SendIndexData{Salt: hex.EncodeToString(salt[:]), Rows: make([]SendIndexRow, 0, len(rows))}
	seen := make(map[string]int, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return SendIndexData{}, errSendIndex
		}
		// Merge old Unicode domain spellings and their IDNA equivalents.
		email, err := suppression.Normalize("email", raw["recipient"].String())
		if err != nil {
			continue
		}
		hash := sha256.Sum256([]byte(data.Salt + ":" + email))
		key := hex.EncodeToString(hash[:])
		index, exists := seen[key]
		if !exists {
			index = len(data.Rows)
			seen[key] = index
			data.Rows = append(data.Rows, SendIndexRow{Key: key})
		}
		row := &data.Rows[index]
		row.SentAt = max(row.SentAt, raw["sent_at"].Int64())
		row.Pending = row.Pending || raw["pending"].Bool()
	}
	return data, nil
}
