package tempmail

import "time"

type UsageResponse struct {
	RequestID string `json:"requestId"`
	Usage     Limits `json:"usage"`
}
type Limits struct {
	Included  uint64    `json:"included"`
	Cap       *uint64   `json:"cap"`
	Limit     uint64    `json:"limit"`
	Used      uint64    `json:"used"`
	Remaining uint64    `json:"remaining"`
	ResetAt   time.Time `json:"resetAt"`
	PerMinute uint64    `json:"perMinute"`
}
type DomainsResponse struct {
	RequestID string   `json:"requestId"`
	Domains   []string `json:"domains"`
}
type Inbox struct {
	ID        string    `json:"id"`
	Address   string    `json:"address"`
	ExpiresAt time.Time `json:"expiresAt"`
	Short     bool      `json:"short"`
}
type InboxResponse struct {
	RequestID string `json:"requestId"`
	Inbox
}
type Page[T any] struct {
	RequestID string  `json:"requestId"`
	Items     []T     `json:"items"`
	Next      *string `json:"next"`
}
type Mail struct {
	ID         string    `json:"id"`
	Sender     *string   `json:"sender"`
	Subject    *string   `json:"subject"`
	ReceivedAt time.Time `json:"receivedAt"`
	RawSize    *uint64   `json:"rawSize"`
}
type Summary struct {
	Mail
	HasAttachments *uint8 `json:"hasAttachments"`
}
type Attachment struct {
	ID       uint64 `json:"id"`
	Filename string `json:"filename"`
}
type Message struct {
	Mail
	RequestID   string       `json:"requestId"`
	Text        *string      `json:"text"`
	Attachments []Attachment `json:"attachments"`
}

// CreateOptions selects an available domain and optional custom name.
// Empty fields are omitted. The zero value requests a random address.
type CreateOptions struct {
	Domain   string `json:"domain,omitempty"`
	Username string `json:"username,omitempty"`
}

// WaitOptions sets a numeric ID threshold and a polling budget.
// Zero durations and attempt count select the defaults.
type WaitOptions struct {
	AfterID     string
	Interval    time.Duration
	Timeout     time.Duration
	MaxAttempts int
}
