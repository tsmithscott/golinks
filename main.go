// Command golinks turns a browser's address bar into a command line for
// bookmarks and searches.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // lets TZ work in a minimal container
)

// version is set at build time.
var version = "dev"

func main() {
	if err := run(); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := LoadConfig(os.Args[1:], os.Getenv, os.Stderr)
	if err != nil {
		return err
	}
	if cfg.ShowVersion {
		fmt.Println("golinks", version)
		return nil
	}

	store, err := OpenStore(cfg.DBPath)
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("%w (golinks runs as user %d, which must own %s and the files in it)", err, os.Getuid(), cfg.DBPath)
	}
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              cfg.Bind,
		Handler:           NewServer(cfg, store).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stopped <- srv.Shutdown(timeout)
	}()

	log.Printf("golinks %s listening on %s with %d links", version, cfg.Bind, len(store.List()))
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-stopped
}
