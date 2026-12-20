// migrate is a forward-only migration entry point, independent of API wiring.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/philanton/pdr-test/internal/postgres"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return fmt.Errorf("DATABASE_URL: supply the PostgreSQL database to migrate")
	}
	return postgres.Migrate(ctx, url)
}
