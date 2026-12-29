package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"tinh-tien-api/internal/app"
	"tinh-tien-api/internal/pkg/config"
	"tinh-tien-api/internal/pkg/db"
)

func main() {
	migrate := flag.Bool("migrate", false, "run database migrations before seeding")
	demo := flag.Bool("demo", false, "empty the demo database (name ending in _demo or _test), then load demo data")
	flag.Parse()

	cfgPath := os.Getenv("CONFIG_PATH")
	if cfgPath == "" {
		cfgPath = "configs/config.yaml"
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	if *demo {
		if err := seedDemo(cfg); err != nil {
			log.Fatalf("seed demo: %v", err)
		}
		return
	}

	gormDB, err := db.Connect(cfg.Database.DSN)
	if err != nil {
		log.Fatalf("connect db: %v", err)
	}

	if *migrate {
		if err := app.Migrate(gormDB); err != nil {
			log.Fatalf("migrate: %v", err)
		}
		log.Println("migrations completed")
	}

	opts := app.DefaultSeedOptions()
	if v := os.Getenv("OWNER_USERNAME"); v != "" {
		opts.OwnerUsername = v
	}
	if v := os.Getenv("OWNER_PHONE"); v != "" {
		opts.OwnerPhone = v
	}
	if v := os.Getenv("OWNER_FULL_NAME"); v != "" {
		opts.OwnerFullName = v
	}
	if v := os.Getenv("OWNER_PASSWORD"); v != "" {
		opts.OwnerPassword = v
	} else if os.Getenv("APP_ENV") == "production" {
		log.Fatal("seed: OWNER_PASSWORD is required when APP_ENV=production (default owner123 is not allowed)")
	}
	if err := app.Seed(gormDB, cfg, opts); err != nil {
		log.Fatalf("seed: %v", err)
	}

	fmt.Printf("seed completed (owner=%s)\n", opts.OwnerUsername)
}

// seedDemo creates, migrates and reloads the demo database.
func seedDemo(cfg *config.Config) error {
	if os.Getenv("APP_ENV") == "production" {
		return fmt.Errorf("not allowed when APP_ENV=production")
	}
	if err := app.EnsureDemoDatabase(cfg.Database.DSN); err != nil {
		return err
	}
	gormDB, err := db.Connect(cfg.Database.DSN)
	if err != nil {
		return err
	}
	if err := app.Migrate(gormDB); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := app.SeedDemo(gormDB, cfg, time.Now()); err != nil {
		return err
	}
	fmt.Println("demo data loaded. Accounts:")
	for _, a := range app.DemoAccounts {
		note := ""
		if !a.Active {
			note = "  (đã khoá, để thử lỗi 403)"
		}
		fmt.Printf("  %-9s %s / %s%s\n", a.Role, a.Username, a.Password, note)
	}
	return nil
}
