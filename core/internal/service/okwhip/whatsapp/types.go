// Package whatsapp owns the manual WhatsApp communication workspace. W1a does
// not connect an account, receive provider messages or send any message.
package whatsapp

import "github.com/gogf/gf/v2/database/gdb"

type Store struct{ DB gdb.DB }

func NewStore(db gdb.DB) *Store { return &Store{DB: db} }

type Status struct {
	Enabled              bool   `json:"enabled"`
	Provider             string `json:"provider"`
	ConnectionStatus     string `json:"connection_status"`
	Mode                 string `json:"mode"`
	CanSend              bool   `json:"can_send"`
	OfficialWindowStatus string `json:"official_window_status"`
}

type IdentityInput struct {
	CompanyID   int64  `json:"company_id"`
	AccountRef  string `json:"account_ref"`
	UserID      string `json:"user_id"`
	Phone       string `json:"phone"`
	DisplayName string `json:"display_name"`
	Notes       string `json:"notes"`
}

type ProfileInput struct {
	CompanyID   int64  `json:"company_id"`
	DisplayName string `json:"display_name"`
	Notes       string `json:"notes"`
}

type Identity struct {
	ID      int64 `json:"id"`
	Version int   `json:"version"`
	IdentityInput
	ConsentStatus           string `json:"consent_status"`
	ConsentSource           string `json:"consent_source"`
	ConsentAt               int64  `json:"consent_at"`
	ConsentDeclaredBy       string `json:"consent_declared_by"`
	Blocked                 bool   `json:"blocked"`
	BlockReason             string `json:"block_reason"`
	DraftAllowed            bool   `json:"draft_allowed"`
	DraftBlockReason        string `json:"draft_block_reason"`
	OfficialWindowStatus    string `json:"official_window_status"`
	LastOfficialInboundAt   int64  `json:"last_official_inbound_at"`
	OfficialWindowExpiresAt int64  `json:"official_window_expires_at"`
	CreatedAt               int64  `json:"created_at"`
	UpdatedAt               int64  `json:"updated_at"`
}

type Company struct {
	ID               int64  `json:"id"`
	Version          int    `json:"version"`
	Name             string `json:"name"`
	Domain           string `json:"domain"`
	Status           string `json:"status"`
	DomainSuppressed bool   `json:"domain_suppressed"`
}

type ConsentInput struct {
	Status string `json:"status"`
	Source string `json:"source"`
	At     int64  `json:"at"`
}

type NoteInput struct {
	Direction  string `json:"direction"`
	Text       string `json:"text"`
	OccurredAt int64  `json:"occurred_at"`
}

type DraftInput struct {
	ID       int64  `json:"id"`
	Version  int    `json:"version"`
	Kind     string `json:"kind"`
	Purpose  string `json:"purpose"`
	Text     string `json:"text"`
	Caption  string `json:"caption"`
	ImageURL string `json:"image_url"`
	Language string `json:"language"`
}

type Draft struct {
	DraftInput
	IdentityID int64  `json:"identity_id"`
	Source     string `json:"source"`
	Status     string `json:"status"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

type TaskInput struct {
	ID      int64  `json:"id"`
	Version int    `json:"version"`
	Title   string `json:"title"`
	DueAt   int64  `json:"due_at"`
}

type Task struct {
	TaskInput
	IdentityID int64  `json:"identity_id"`
	Status     string `json:"status"`
	Source     string `json:"source"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

type Event struct {
	ID         int64  `json:"id"`
	IdentityID int64  `json:"identity_id"`
	Kind       string `json:"kind"`
	Source     string `json:"source"`
	Actor      string `json:"actor"`
	Direction  string `json:"direction"`
	Text       string `json:"text"`
	RelatedID  int64  `json:"related_id"`
	OccurredAt int64  `json:"occurred_at"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

type ListInput struct {
	CompanyID     int64  `json:"company_id"`
	Query         string `json:"query"`
	ConsentStatus string `json:"consent_status"`
	BlockedOnly   bool   `json:"blocked_only"`
	Limit         int    `json:"limit"`
	Offset        int    `json:"offset"`
}

type Page[T any] struct {
	List  []T `json:"list"`
	Total int `json:"total"`
}

type Detail struct {
	Identity Identity    `json:"identity"`
	Company  Company     `json:"company"`
	Timeline Page[Event] `json:"timeline"`
	Drafts   Page[Draft] `json:"drafts"`
	Tasks    Page[Task]  `json:"tasks"`
}

type Mutation struct {
	Identity  Identity `json:"identity"`
	RelatedID int64    `json:"related_id"`
}
