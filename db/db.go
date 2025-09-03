package db

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool is a global connection pool accessible to handlers
var Pool *pgxpool.Pool

// Connect opens the connection pool using DATABASE_URL from env
func Connect() error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return Err("DATABASE_URL env var is empty")
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return err
	}

	// Keep pool small → better for Neon serverless
	cfg.MaxConns = 5
	cfg.MinConns = 0
	cfg.HealthCheckPeriod = 30 * time.Second
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.MaxConnLifetime = 30 * time.Minute

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	Pool, err = pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}

	// Ping to verify connection
	if err := Pool.Ping(ctx); err != nil {
		return err
	}

	log.Println("✅ connected to Postgres")
	return nil
}

// tiny error helper
type strErr string

func (e strErr) Error() string { return string(e) }
func Err(s string) error       { return strErr(s) }
