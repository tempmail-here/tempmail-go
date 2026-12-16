// Command usage checks the remaining monthly allowance.
package main

import (
	"context"
	"fmt"
	"os"

	tempmail "github.com/tempmail-here/tempmail-go"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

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
