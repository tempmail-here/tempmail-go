# TempMail.here for Go

Receive email in applications you control with the [TempMail.here](https://tempmail.here/) API. This client uses Go 1.23+ and the standard library. All operations accept a context and respect cancellation.

## Install from source

Until a tagged release is available, clone the source next to your Go module. Run these commands in your application module.

```sh
git clone https://github.com/tempmail-here/tempmail-go.git ../tempmail-go
go mod edit -replace github.com/tempmail-here/tempmail-go=../tempmail-go
go get github.com/tempmail-here/tempmail-go
```

## Check your allowance

Create a read-only key under [API keys](https://tempmail.here/account/api-keys/) with an active Premium subscription. Store it as TEMPMAIL_KEY through your server's secret manager. Use a read/write key only for creating inboxes and deleting resources.

Run `go run ./examples/usage` in the SDK checkout or use this function in an application with imports for context, fmt, os and `tempmail "github.com/tempmail-here/tempmail-go"`.

```go
func run() error {
	client, err := tempmail.New(os.Getenv("TEMPMAIL_KEY"))
	if err != nil {
		return err
	}
	defer client.Close()

	result, err := client.Usage(context.Background())
	if err != nil {
		return err
	}
	fmt.Println(result.Usage.Remaining)
	return nil
}
```

## Read the next message

Pass a client, context, inbox ID and the highest message ID already seen. Use an empty threshold to accept existing messages.

```go
func original(ctx context.Context, c *tempmail.Client, box, after string) ([]byte, error) {
    msg, err := c.WaitForMessage(ctx, box, tempmail.WaitOptions{AfterID: after})
    if err != nil {
        return nil, err
    }
    return c.DownloadRaw(ctx, box, msg.ID)
}
```

Polling scans the newest page for a larger numeric ID, which can miss older mail during bursts. Defaults are six checks at most, starting immediately, ten seconds apart, within one minute. Set Interval, Timeout and MaxAttempts in WaitOptions to adjust the budget. Each successful check costs one call, even when empty. A successful original download costs another call.

## Operations

- Use Usage and Domains for account limits and available email suffixes.
- Use CreateInbox with CreateOptions{} for a random address, or set Username and Domain. GetInbox returns the current expiry. DeleteInbox ends access to the mailbox and its mail.
- Start ListInboxes and ListMessages with an empty cursor. Pass *page.Next to the same method while page.Next is non-nil. Pages contain up to 25 items. Keep all IDs as decimal strings.
- GetMessage returns text and attachment metadata. Use DownloadAttachment with a zero-based index, DownloadRaw for the original EML and DeleteMessage to remove a message. Downloads are buffered in memory. Treat filenames and content as untrusted.

## Errors, limits and safety

Use errors.As with a *tempmail.APIError target to inspect Status, Code, RetryAfter and RequestID. Check the key on 401 and the subscription or scope on 403. An inaccessible or expired inbox can return 404. On 429 stop and respect RetryAfter if positive. Check the allowance and reset time for quota_exhausted.

All keys share ten requests per UTC minute. Usage only consumes a minute slot. Each other successful request costs one monthly call. Premium includes 200 calls per UTC month on monthly plans and 300 on annual plans. Your account cap can lower the limit.

Each request has a ten-second timeout. Shorten it with context.WithTimeout. Check errors.Is for context.Canceled and context.DeadlineExceeded. Exhausting the polling budget also returns context.DeadlineExceeded. The SDK adds no retry loop. Retry transient read failures only within budget. Reconcile writes before repeating them, as a lost response may hide a successful operation.

Never log keys, headers, mail, codes or complete responses. Share a request ID with support instead. The client can be reused across goroutines. Call Close to release idle connections.

## Development

Run `go test ./...` and `go vet ./...`. Tests use shared synthetic fixtures and a loopback HTTP server without real API keys.

[Developer Center](https://tempmail.here/docs/) · [Contract](https://github.com/tempmail-here/tempmail-api) · [Contributing](https://github.com/tempmail-here/.github/blob/main/CONTRIBUTING.md) · [Release checklist](https://github.com/tempmail-here/tempmail-api/blob/main/MAINTENANCE.md)

For private support email support@tempmail.here.

## License

[MIT](LICENSE)
