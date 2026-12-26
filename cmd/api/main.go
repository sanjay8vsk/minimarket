package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sanjay8vsk/minimarket/internal/database"
	"github.com/sanjay8vsk/minimarket/internal/handler"
)

func main() {
	// log.Fatal is safe here: run has returned, so its defers have finished.
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	log.Println("MiniMarket API starting")

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is not set")
	}
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	// ctx is cancelled on Ctrl+C or SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Stop waiting if the database does not answer within 5 seconds.
	connectCtx, cancelConnect := context.WithTimeout(ctx, 5*time.Second)
	defer cancelConnect()
	pool, err := database.Connect(connectCtx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	defer func() {
		pool.Close()
		log.Println("PostgreSQL pool closed")
	}()
	log.Println("PostgreSQL connection established")

	server := &http.Server{
		Addr:              addr,
		Handler:           handler.NewRouter(pool),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
	}

	// ErrServerClosed only means that Shutdown was called, so it is not a failure.
	serverErr := make(chan error, 1)
	go func() {
		log.Printf("HTTP server starting on %s", addr)
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		return fmt.Errorf("HTTP server: %w", err)
	case <-ctx.Done():
	}

	stop() // a second Ctrl+C now stops the program at once
	log.Println("Shutting down HTTP server")

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownCtx); err != nil {
		// Cut off the remaining requests, so that they release their database
		// connections. Otherwise pool.Close would keep waiting for them.
		server.Close()
		return fmt.Errorf("shut down HTTP server: %w", err)
	}
	log.Println("HTTP server stopped")
	return nil
}
