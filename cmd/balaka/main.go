package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/blob"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/afrimadonidinata/balaka-go/internal/web"
	"github.com/afrimadonidinata/balaka-go/schema"
	"github.com/jackc/pgx/v5/pgxpool"
)

var commit, tag string

func main() {
	initDB := flag.Bool("init", false, "initialize an empty database and exit")
	mode := flag.String("storage-migrate", "", "offline encrypted upload migration: plan, copy or verify")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	if *mode != "" {
		if *initDB {
			log.Fatal("migration cannot initialize a database")
		}
		if err := migrate(context.Background(), db, *mode); err != nil {
			fatalError(err)
		}
		return
	}
	err = db.AcquireFunc(ctx, func(conn *pgxpool.Conn) error {
		if *initDB {
			return schema.Initialize(ctx, conn.Conn())
		}
		return schema.UpgradeExisting(ctx, conn.Conn())
	})
	if err != nil {
		fatalError(err)
	}
	if *initDB {
		fmt.Println("Database initialized. No default administrator.")
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok && commit == "" {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && len(setting.Value) >= 7 {
				commit = setting.Value[:7]
			}
		}
	}
	store, err := blob.Open(ctx, blob.FromEnv("APP_"))
	if err != nil {
		fatalError(err)
	}
	if store != nil {
		defer store.Close()
	}
	cfg := web.Config{Store: store, Profile: os.Getenv("APP_PROFILE"), Key: os.Getenv("APP_ENCRYPTION_KEY"), Commit: commit, Tag: tag}
	cfg.Remember, err = web.ParseRemember(os.Getenv("APP_REMEMBER_ME_ENABLED"), os.Getenv("APP_REMEMBER_ME_DURATION"), os.Getenv("APP_REMEMBER_ME_REQUIRE_MFA"))
	if err != nil {
		log.Fatal(err)
	}
	switch os.Getenv("APP_SETUP_ENABLED") {
	case "", "false":
	case "true":
		cfg.Setup = true
	case "auto":
		cfg.AutoSetup = true
	default:
		log.Fatal("APP_SETUP_ENABLED must be auto, true or false")
	}
	cfg.Turnstile = web.TurnstileConfig{
		SiteKey:   os.Getenv("APP_TURNSTILE_SITE_KEY"),
		SecretKey: os.Getenv("APP_TURNSTILE_SECRET_KEY"),
	}
	cfg.OIDC = web.OIDCConfig{Mode: os.Getenv("APP_AUTH_MODE"), Origin: os.Getenv("APP_BASE_URL"), Issuer: os.Getenv("APP_OIDC_ISSUER"), ClientID: os.Getenv("APP_OIDC_CLIENT_ID"), Secret: os.Getenv("APP_OIDC_CLIENT_SECRET"), Name: os.Getenv("APP_OIDC_PROVIDER_NAME"), Scopes: os.Getenv("APP_OIDC_SCOPES"), Auth: os.Getenv("APP_OIDC_CLIENT_AUTH")}
	cfg.TelegramSecret = os.Getenv("APP_TELEGRAM_WEBHOOK_SECRET")
	if roles, ok := os.LookupEnv("APP_MFA_REQUIRED_ROLES"); ok {
		cfg.RequiredRoles = []string{}
		for _, role := range strings.Split(roles, ",") {
			if strings.TrimSpace(role) != "" {
				cfg.RequiredRoles = append(cfg.RequiredRoles, strings.TrimSpace(role))
			}
		}
	}
	cfg.SendReset, err = web.ResetSender()
	if err != nil {
		fatalError(err)
	}
	handler, err := web.New(ctx, db, cfg)
	if err != nil {
		fatalError(err)
	}
	if os.Getenv("APP_RECURRING_ENABLED") == "true" || os.Getenv("APP_PAYROLL_ENABLED") == "true" {
		go func() {
			tick := time.NewTicker(time.Hour)
			defer tick.Stop()
			for {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				if os.Getenv("APP_RECURRING_ENABLED") == "true" {
					if err := web.RunDue(ctx, db); err != nil {
						log.Print("Recurring transaction batch failed")
					}
				}
				if os.Getenv("APP_PAYROLL_ENABLED") == "true" {
					if err := web.RunPayroll(ctx, db, time.Now()); err != nil {
						log.Print("Payroll batch failed")
					}
				}
				cancel()
				<-tick.C
			}
		}()
	}
	addr := os.Getenv("APP_LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:10000"
	}
	srv := http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	log.Printf("Listening on %s", srv.Addr)
	fatalError(srv.ListenAndServe())
}

func fatalError(err error) {
	message := err.Error()
	log.Fatal(security.LogMessage(&message))
}
