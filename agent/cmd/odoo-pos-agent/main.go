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
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("configuration: %v", err)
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
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go worker.Run(ctx, 5*time.Second)

	server, err := httpapi.New(cfg, db, worker.Trigger)
	if err != nil {
		log.Fatalf("proxy cache: %v", err)
	}
	if err := server.Run(ctx); err != nil {
		log.Fatalf("http server: %v", err)
	}
}
