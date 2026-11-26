package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/FrontEnd07/pos-local-agent/agent/internal/config"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/httpapi"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/store"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/syncer"
)

func main() {
	configPath := os.Getenv("ODOO_POS_AGENT_CONFIG")
	if configPath == "" {
		configPath = "/etc/odoo-pos-agent/config.json"
	}
	cfg, configured, err := config.LoadForStartup(configPath)
	if err != nil {
		log.Fatalf("configuration: %v", err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if !configured {
		log.Printf("initial setup required; open http://%s/setup", cfg.ListenAddress)
		if err := httpapi.RunSetup(ctx, configPath, cfg); err != nil {
			log.Fatalf("setup server: %v", err)
		}
		return
	}

	db, err := store.Open(cfg.DatabasePath)
	if err != nil {
		log.Fatalf("sqlite: %v", err)
	}
	defer db.Close()
	if err := db.Recover(context.Background()); err != nil {
		log.Fatalf("recover outbox: %v", err)
	}

	worker := syncer.New(db, cfg)
	go worker.Run(ctx, 5*time.Second)

	server, err := httpapi.New(cfg, configPath, db, worker.Trigger)
	if err != nil {
		log.Fatalf("proxy cache: %v", err)
	}
	if err := server.Run(ctx); err != nil {
		log.Fatalf("http server: %v", err)
	}
}
