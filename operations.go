package tempmail

import (
	"context"
	"strconv"
	"time"
)

func (c *Client) Usage(ctx context.Context) (*UsageResponse, error) {
	return read[UsageResponse](ctx, c, "/usage", nil)
}
func (c *Client) Domains(ctx context.Context) (*DomainsResponse, error) {
	return read[DomainsResponse](ctx, c, "/domains", nil)
}

func list[T any](ctx context.Context, c *Client, path, before string) (*Page[T], error) {
	if before != "" {
		if !validID(before) {
			return nil, ErrInvalidInput
		}
		path += "?before=" + before
	}
	return read[Page[T]](ctx, c, path, nil)
}

// ListInboxes returns up to 25 inboxes. Pass "" to start.
func (c *Client) ListInboxes(ctx context.Context, before string) (*Page[Inbox], error) {
	return list[Inbox](ctx, c, "/inboxes", before)
}

func (c *Client) CreateInbox(ctx context.Context, opts CreateOptions) (*InboxResponse, error) {
	return read[InboxResponse](ctx, c, "/inboxes", &opts)
}
func (c *Client) GetInbox(ctx context.Context, id string) (*InboxResponse, error) {
	if !validID(id) {
		return nil, ErrInvalidInput
	}
	return read[InboxResponse](ctx, c, "/inboxes/"+id, nil)
}
func (c *Client) DeleteInbox(ctx context.Context, id string) error {
	if !validID(id) {
		return ErrInvalidInput
	}
	_, err := c.request(ctx, "DELETE", "/inboxes/"+id, nil, "")
	return err
}

func messages(box string) string    { return "/inboxes/" + box + "/messages" }
func message(box, id string) string { return messages(box) + "/" + id }

// ListMessages returns the newest messages first. Use the previous page's
// Next cursor to continue, or "" for the first page.
func (c *Client) ListMessages(ctx context.Context, box, before string) (*Page[Summary], error) {
	if !validID(box) {
		return nil, ErrInvalidInput
	}
	return list[Summary](ctx, c, messages(box), before)
}
func (c *Client) GetMessage(ctx context.Context, box, id string) (*Message, error) {
	if !validID(box) || !validID(id) {
		return nil, ErrInvalidInput
	}
	return read[Message](ctx, c, message(box, id), nil)
}
func (c *Client) DeleteMessage(ctx context.Context, box, id string) error {
	if !validID(box) || !validID(id) {
		return ErrInvalidInput
	}
	_, err := c.request(ctx, "DELETE", message(box, id), nil, "")
	return err
}
func (c *Client) DownloadRaw(ctx context.Context, box, id string) ([]byte, error) {
	if !validID(box) || !validID(id) {
		return nil, ErrInvalidInput
	}
	return c.request(ctx, "GET", message(box, id)+"/raw", nil, "message/rfc822")
}
func (c *Client) DownloadAttachment(ctx context.Context, box, id string, index int) ([]byte, error) {
	if !validID(box) || !validID(id) || index < 0 || index > 9999999 {
		return nil, ErrInvalidInput
	}
	return c.request(ctx, "GET", message(box, id)+"/attachments/"+strconv.Itoa(index), nil, "application/octet-stream")
}

// WaitForMessage scans the first page for a message above AfterID.
// The default budget is six checks, ten seconds apart, within one minute.
// Each successful check costs one API call. The first failure stops polling.
func (c *Client) WaitForMessage(ctx context.Context, box string, o WaitOptions) (*Summary, error) {
	if (o.AfterID != "" && !validID(o.AfterID)) || o.Interval < 0 || o.Timeout < 0 || o.MaxAttempts < 0 {
		return nil, ErrInvalidInput
	}
	if o.Interval == 0 {
		o.Interval = 10 * time.Second
	}
	if o.Timeout == 0 {
		o.Timeout = time.Minute
	}
	if o.MaxAttempts == 0 {
		o.MaxAttempts = 6
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	for i := 0; i < o.MaxAttempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(o.Interval):
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page, err := c.ListMessages(ctx, box, "")
		if err != nil {
			return nil, err
		}
		for j, item := range page.Items {
			if len(item.ID) > len(o.AfterID) || (len(item.ID) == len(o.AfterID) && item.ID > o.AfterID) {
				return &page.Items[j], nil
			}
		}
	}
	return nil, context.DeadlineExceeded
}
