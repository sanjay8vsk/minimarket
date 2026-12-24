package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/sanjay8vsk/minimarket/internal/database"
)

func main() {
	log.Println("MiniMarket API starting")

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL is not set")
	}

	// Stop waiting if the database does not answer within 5 seconds.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	pool, err := database.Connect(ctx, databaseURL)
	cancel() // not deferred, because log.Fatal exits without running defers
	if err != nil {
		log.Fatalf("connect to PostgreSQL: %v", err)
	}
	defer pool.Close()

	log.Println("PostgreSQL connection established")
}
