package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/afrimadonidinata/balaka-go/internal/blob"
	"github.com/jackc/pgx/v5/pgxpool"
)

func migrate(ctx context.Context, db *pgxpool.Pool, mode string) error {
	src, e := blob.Open(ctx, blob.FromEnv("APP_"))
	if e != nil || src == nil {
		return errors.New("invalid migration source")
	}
	defer src.Close()
	dst, e := blob.Open(ctx, blob.FromEnv("TARGET_"))
	if e != nil || dst == nil {
		return errors.New("invalid migration target")
	}
	defer dst.Close()
	refs, e := blob.Inventory(ctx, db)
	if e != nil {
		return errors.New("cannot read storage inventory")
	}
	report, e := blob.Migrate(ctx, mode, os.Getenv("APP_ENCRYPTION_KEY"), src, dst, refs)
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		return err
	}
	if e != nil {
		return errors.New("migration incomplete, check settings, permissions and inventory before retrying")
	}
	return nil
}
