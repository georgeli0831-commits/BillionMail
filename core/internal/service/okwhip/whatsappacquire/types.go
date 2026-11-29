// Package whatsappacquire builds immutable, bounded review suggestions from
// imported companies. It never creates identities, opens chats or sends messages.
package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/channelcontact"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"github.com/gogf/gf/v2/database/gdb"
)

type Store struct{ DB gdb.DB }

func NewStore(db gdb.DB) *Store { return &Store{DB: db} }

type ChannelFilters struct {
	Availability string `json:"availability"`
	Provenance   string `json:"provenance"`
	Identity     string `json:"identity"`
	Followup     string `json:"followup"`
}

type StartInput struct {
	StrategyID      int64            `json:"strategy_id"`
	StrategyVersion int              `json:"strategy_version"`
	Filters         sourcing.Filters `json:"filters"`
	ChannelFilters  ChannelFilters   `json:"channel_filters"`
}

type Run struct {
	sourcingsearch.Run
	ChannelFilters ChannelFilters `json:"channel_filters"`
}

type Identity struct {
	ID            int64  `json:"id"`
	Version       int    `json:"version"`
	DisplayName   string `json:"display_name"`
	Phone         string `json:"phone"`
	ConsentStatus string `json:"consent_status"`
	Blocked       bool   `json:"blocked"`
}

type Followup struct {
	OpenCount    int `json:"open_count"`
	OverdueCount int `json:"overdue_count"`
	DoneCount    int `json:"done_count"`
}

type Hit struct {
	sourcingsearch.Hit
	ChannelContacts channelcontact.Result `json:"channel_contacts"`
	Identities      []Identity            `json:"identities"`
	IdentitiesTotal int                   `json:"identities_total"`
	Followup        Followup              `json:"followup"`
}

type Page struct {
	Run        Run    `json:"run"`
	Hits       []Hit  `json:"hits"`
	Unknowns   []Hit  `json:"unknowns"`
	NextCursor string `json:"next_cursor"`
	Total      int    `json:"total"`
}
