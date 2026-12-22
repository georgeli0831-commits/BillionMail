package outreach

import (
	"bytes"
	"context"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"github.com/gogf/gf/v2/database/gdb"
)

type AmandaSendIndexInput struct{}

func (*AmandaSendIndexInput) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '{' || raw[len(raw)-1] != '}' || len(bytes.TrimSpace(raw[1:len(raw)-1])) != 0 {
		return ErrRequest
	}
	return nil
}

type AmandaSendIndexData struct {
	bulkmail.SendIndexData
	// null means unavailable, distinct from a successful empty lookup.
	Companies []amandaCompanyRow `json:"companies"`
}
type AmandaSendIndexRow = bulkmail.SendIndexRow

// Apply the same owner and mailbox checks as AmandaGroups. Release the
// delivery lock before the read-only snapshot, which cannot authorize a send.
func AmandaSendIndex(ctx context.Context, db gdb.DB, actor int64, _ AmandaSendIndexInput) (AmandaSendIndexData, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	status, err := AmandaStatusFor(ctx, db, actor, AmandaLookup{})
	if err != nil {
		return AmandaSendIndexData{}, safe(err)
	}
	if !status.CanSetLimit {
		return AmandaSendIndexData{}, ErrPaused
	}
	out, err := bulkmail.SendIndex(ctx, db, actor, status.Sender)
	if err != nil {
		return AmandaSendIndexData{}, ErrUnavailable
	}
	return AmandaSendIndexData{SendIndexData: out, Companies: amandaCompanyIndex(ctx, db, actor, status.Sender, out.Salt)}, nil
}
