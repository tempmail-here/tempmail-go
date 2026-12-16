package tempmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func local(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := New("synthetic")
	if err != nil {
		t.Fatal(err)
	}
	c.base = server.URL + "/api/v1"
	t.Cleanup(c.Close)
	return c
}

type fixture struct {
	Method, Path, Type string
	Status             int
	Body, Response     json.RawMessage
}

func fixtures(t *testing.T) map[string]fixture {
	b, err := os.ReadFile("fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var f map[string]fixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestContract(t *testing.T) {
	ctx := context.Background()
	cases := fixtures(t)
	if len(cases) != 11 {
		t.Fatal("check operation coverage")
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			c := local(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != f.Method || r.URL.RequestURI() != "/api/v1"+f.Path || r.Header.Get("Authorization") != "Bearer synthetic" {
					t.Error("request mismatch")
				}
				b, _ := io.ReadAll(r.Body)
				if string(b) != string(f.Body) || len(b) > 0 && r.Header.Get("Content-Type") != "application/json" {
					t.Error("body mismatch")
				}
				w.Header().Set("Content-Type", f.Type)
				w.WriteHeader(f.Status)
				if f.Status == 204 {
					return
				}
				if f.Type == "application/json" {
					w.Write(f.Response)
					return
				}
				var s string
				if err := json.Unmarshal(f.Response, &s); err != nil {
					t.Error(err)
				}
				io.WriteString(w, s)
			})
			var out any
			var err error
			switch name {
			case "usage":
				out, err = c.Usage(ctx)
			case "domains":
				out, err = c.Domains(ctx)
			case "listInboxes":
				out, err = c.ListInboxes(ctx, "")
			case "createInbox":
				out, err = c.CreateInbox(ctx, CreateOptions{})
			case "getInbox":
				out, err = c.GetInbox(ctx, "12")
			case "deleteInbox":
				err = c.DeleteInbox(ctx, "12")
			case "listMessages":
				out, err = c.ListMessages(ctx, "12", "")
			case "getMessage":
				out, err = c.GetMessage(ctx, "12", "34")
			case "deleteMessage":
				err = c.DeleteMessage(ctx, "12", "34")
			case "downloadRaw":
				out, err = c.DownloadRaw(ctx, "12", "34")
			case "downloadAttachment":
				out, err = c.DownloadAttachment(ctx, "12", "34", 0)
			default:
				t.Fatal("missing test")
			}
			if err != nil || calls.Load() != 1 {
				t.Fatalf("expected one successful call: %v", err)
			}
			if data, ok := out.([]byte); ok {
				out = string(data)
			}
			b, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			var actual, want any
			if json.Unmarshal(b, &actual) != nil || json.Unmarshal([]byte(strings.ReplaceAll(string(f.Response), ".000Z", "Z")), &want) != nil || !reflect.DeepEqual(actual, want) {
				t.Fatal("fixture mismatch")
			}
		})
	}
}

func TestErrors(t *testing.T) {
	for status, code := range map[int]string{401: "invalid_key", 403: "insufficient_scope", 404: "inbox_not_found", 429: "quota_exhausted", 503: "service_unavailable", 500: "private_body"} {
		t.Run(code, func(t *testing.T) {
			var calls atomic.Int32
			c := local(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Retry-After", "42")
				w.WriteHeader(status)
				fmt.Fprintf(w, `{"error":%q}`, code)
			})
			ctx := context.Background()
			_, err := c.CreateInbox(ctx, CreateOptions{})
			var api *APIError
			expected := code
			if status == 500 {
				expected = "http_error"
			}
			if !errors.As(err, &api) || api.Code != expected || api.Status != status || api.RetryAfter != 42*time.Second {
				t.Fatal("unexpected error")
			}
			if err = c.DeleteInbox(ctx, "12"); err == nil {
				t.Fatal("expected failure")
			}
			if _, err = c.WaitForMessage(ctx, "12", WaitOptions{}); err == nil || calls.Load() != 3 {
				t.Fatal("unexpected retry")
			}
		})
	}
}

func TestPolling(t *testing.T) {
	msg := fixtures(t)["listMessages"]
	var calls atomic.Int32
	c := local(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch calls.Add(1) {
		case 1:
			if r.URL.RawQuery != "before=34" {
				t.Error("cursor missing")
			}
			io.WriteString(w, `{"requestId":"12345678-1234-4123-8123-123456789012","items":[],"next":null}`)
		default:
			w.Write(msg.Response)
		}
	})
	ctx := context.Background()
	first, err := c.ListMessages(ctx, "12", "34")
	if err != nil || len(first.Items) != 0 {
		t.Fatal("expected empty page")
	}
	hit, err := c.WaitForMessage(ctx, "12", WaitOptions{AfterID: "9"})
	if err != nil || hit.ID != "34" {
		t.Fatal("numeric comparison")
	}
	_, err = c.WaitForMessage(ctx, "12", WaitOptions{AfterID: "34", Interval: time.Millisecond, MaxAttempts: 2})
	if !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 4 {
		t.Fatal("budget")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = c.WaitForMessage(cancelled, "12", WaitOptions{})
	if !errors.Is(err, context.Canceled) || calls.Load() != 4 {
		t.Fatal("cancelled")
	}
}

func TestTimeout(t *testing.T) {
	c := local(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.Usage(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestValidation(t *testing.T) {
	ctx := context.Background()
	c := local(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"requestId":"12345678-1234-4123-8123-123456789012","usage":{}}`)
	})
	if strings.Contains(fmt.Sprintf("%v %+v %#v", c, c, c), "synthetic") {
		t.Fatal("client exposed token")
	}
	for _, id := range []string{"0", "../", "18446744073709551616", "01", "private_body"} {
		if _, err := c.GetInbox(ctx, id); err != ErrInvalidInput {
			t.Fatal("bad ID accepted")
		}
	}
	if _, err := c.Usage(ctx); err != ErrInvalidResponse {
		t.Fatal("bad response accepted")
	}
	if _, err := c.DownloadRaw(ctx, "12", "34"); err != ErrInvalidResponse {
		t.Fatal("bad media type accepted")
	}
}

func TestRedirect(t *testing.T) {
	var calls atomic.Int32
	c := local(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
	})
	if _, err := c.CreateInbox(context.Background(), CreateOptions{}); err == nil || calls.Load() != 1 {
		t.Fatal("followed redirect")
	}
}

func TestOriginalExample(t *testing.T) {
	cases := fixtures(t)
	c := local(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/inboxes/12/messages":
			w.Header().Set("Content-Type", "application/json")
			w.Write(cases["listMessages"].Response)
		case "/api/v1/inboxes/12/messages/34/raw":
			w.Header().Set("Content-Type", "message/rfc822")
			io.WriteString(w, "Subject: Test\r\n\r\nTest")
		default:
			t.Error("unexpected path")
		}
	})
	original := func(ctx context.Context, c *Client, box, after string) ([]byte, error) {
		msg, err := c.WaitForMessage(ctx, box, WaitOptions{AfterID: after})
		if err != nil {
			return nil, err
		}
		return c.DownloadRaw(ctx, box, msg.ID)
	}
	data, err := original(context.Background(), c, "12", "33")
	if err != nil || string(data) != "Subject: Test\r\n\r\nTest" {
		t.Fatal("example failed")
	}
}
