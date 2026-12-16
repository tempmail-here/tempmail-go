// Package tempmail provides a context-aware client for the TempMail.here v1 API.
package tempmail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

var (
	ErrInvalidInput    = errors.New("tempmail: invalid input")
	ErrInvalidResponse = errors.New("tempmail: invalid response")
	ErrNetwork         = errors.New("tempmail: network failure")
	requestID          = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$")
	token              = regexp.MustCompile("^[A-Za-z0-9_-]+$")
)

// APIError reports the public error code and retry delay, if provided.
type APIError struct {
	Status     int
	Code       string
	RequestID  string
	RetryAfter time.Duration
}

func (e *APIError) Error() string { return "tempmail: " + strconv.Itoa(e.Status) + " " + e.Code }

func responseError(r *http.Response, data []byte) *APIError {
	e := &APIError{Status: r.StatusCode, Code: "http_error"}
	var body struct{ Error string }
	if json.Unmarshal(data, &body) == nil {
		switch body.Error {
		case "invalid_request", "invalid_cursor", "invalid_domain", "invalid_username", "invalid_key",
			"premium_required", "insufficient_scope", "not_found", "inbox_not_found", "message_not_found",
			"attachment_not_found", "download_unavailable", "method_not_allowed", "address_unavailable",
			"mailbox_limit", "rate_limited", "quota_exhausted", "premium_custom_limit", "service_unavailable",
			"domains_unavailable", "storage_unavailable":
			e.Code = body.Error
		}
	}
	if rid := r.Header.Get("X-Request-ID"); requestID.MatchString(rid) {
		e.RequestID = rid
	}
	if secs, err := strconv.ParseUint(r.Header.Get("Retry-After"), 10, 32); err == nil {
		e.RetryAfter = time.Duration(secs) * time.Second
	}
	return e
}

// Client may be shared between goroutines. Construct one with New.
type Client struct {
	key  string
	base string
	http *http.Client
}

func (Client) String() string   { return "tempmail.Client" }
func (Client) GoString() string { return "tempmail.Client" }

// New creates a client with a ten-second timeout per request.
func New(key string) (*Client, error) {
	if !token.MatchString(key) {
		return nil, ErrInvalidInput
	}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		transport = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	return &Client{key: key, base: "https://tempmail.here/api/v1", http: &http.Client{
		Timeout: 10 * time.Second, Transport: transport.Clone(),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// Close releases idle connections without interrupting active requests.
func (c *Client) Close() { c.http.CloseIdleConnections() }

func transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return ErrNetwork
}

func (c *Client) request(ctx context.Context, method, path string, body []byte, typ string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, ErrInvalidInput
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	status := http.StatusOK
	switch method {
	case "POST":
		req.Header.Set("Content-Type", "application/json")
		status = http.StatusCreated
	case "DELETE":
		status = http.StatusNoContent
	}
	r, err := c.http.Do(req)
	if err != nil {
		return nil, transportError(ctx, err)
	}
	defer r.Body.Close()
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(r.Body, 8192))
		return nil, responseError(r, data)
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if r.StatusCode != status || (typ != "" && media != typ) {
		return nil, ErrInvalidResponse
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, transportError(ctx, err)
	}
	return data, nil
}

func validID(s string) bool {
	if s == "" || s[0] == '0' {
		return false
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

// Validate required fields independently of their zero values. An explicit
// null is permitted only for fields marked with a question mark.
type fields map[string]json.RawMessage

func (f fields) has(names ...string) bool {
	for _, name := range names {
		nullable := name[0] == '?'
		if nullable {
			name = name[1:]
		}
		if v, ok := f[name]; !ok || (!nullable && string(v) == "null") {
			return false
		}
	}
	return true
}
func (f fields) idValid() bool {
	var id string
	return json.Unmarshal(f["id"], &id) == nil && validID(id)
}
func (f fields) inbox() bool { return f.idValid() && f.has("address", "expiresAt", "short") }
func (f fields) mail() bool {
	return f.idValid() && f.has("?sender", "?subject", "?rawSize", "receivedAt")
}

func validResponse(data []byte, out any) bool {
	var f fields
	var rid string
	if json.Unmarshal(data, &f) != nil || json.Unmarshal(f["requestId"], &rid) != nil || !requestID.MatchString(rid) {
		return false
	}
	switch v := out.(type) {
	case *UsageResponse:
		var usage fields
		return json.Unmarshal(f["usage"], &usage) == nil && usage.has("included", "?cap", "limit", "used", "remaining", "resetAt", "perMinute")
	case *DomainsResponse:
		if v.Domains == nil {
			return false
		}
		for _, domain := range v.Domains {
			if domain == "" {
				return false
			}
		}
		return true
	case *InboxResponse:
		return f.inbox()
	case *Message:
		var files []fields
		if !f.mail() || !f.has("?text", "attachments") || json.Unmarshal(f["attachments"], &files) != nil {
			return false
		}
		for _, file := range files {
			if !file.has("id", "filename") {
				return false
			}
		}
		return true
	case *Page[Inbox], *Page[Summary]:
		var items []fields
		if !f.has("items", "?next") || json.Unmarshal(f["items"], &items) != nil || len(items) > 25 {
			return false
		}
		var next *string
		if json.Unmarshal(f["next"], &next) != nil || (next != nil && !validID(*next)) {
			return false
		}
		for i, item := range items {
			if p, ok := v.(*Page[Summary]); ok {
				if len(p.Items) != len(items) {
					return false
				}
				flag := p.Items[i].HasAttachments
				if !item.mail() || !item.has("?hasAttachments") || (flag != nil && *flag > 1) {
					return false
				}
			} else if !item.inbox() {
				return false
			}
		}
		return true
	}
	return false
}

func read[T any](ctx context.Context, c *Client, path string, opts *CreateOptions) (*T, error) {
	method := "GET"
	var body []byte
	if opts != nil {
		method = "POST"
		body, _ = json.Marshal(opts)
	}
	data, err := c.request(ctx, method, path, body, "application/json")
	if err != nil {
		return nil, err
	}
	var out T
	if json.Unmarshal(data, &out) != nil || !validResponse(data, &out) {
		return nil, ErrInvalidResponse
	}
	return &out, nil
}
