package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/sudo-odner/minor/backend/services/message_service/internal/migrator"
)

func main() {
	log.Printf("INFO: Starting migrator...")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbHosts := strings.TrimSpace(os.Getenv("CASSANDRA_HOSTS"))
	if dbHosts == "" {
		log.Fatal("CASSANDRA_HOSTS is required")
	}
	keyspace := os.Getenv("CASSANDRA_KEYSPACE")
	if keyspace == "" {
		keyspace = "chat"
	}
	if !regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`).MatchString(keyspace) {
		log.Fatal("invalid CASSANDRA_KEYSPACE")
	}
	if err := migrator.RunMigrations(ctx, strings.Split(dbHosts, ","), keyspace, 5, 5*time.Second); err != nil {
		log.Fatalf("migration failed: %v", err)
	}
	log.Print("Migrations applied")
}
