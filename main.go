// Command homepage serves a fast, editable page that lists self-hosted sites.
//
// Configuration (environment variables):
//
//	ADDR        listen address            (default ":8080")
//	DATA_DIR    holds data.json, themes/  (default "data")
//	ICONS_DIR   bundled SVG icons         (default "icons")
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jonas/homepage/internal/icons"
	"github.com/jonas/homepage/internal/page"
	"github.com/jonas/homepage/internal/server"
	"github.com/jonas/homepage/internal/store"
	"github.com/jonas/homepage/internal/themes"
	"github.com/jonas/homepage/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	addr := env("ADDR", ":8080")
	dataDir := env("DATA_DIR", "data")
	iconsDir := env("ICONS_DIR", "icons")

	st, err := store.Open(filepath.Join(dataDir, "data.json"))
	if err != nil {
		return err
	}
	idx := icons.Load(iconsDir)
	th := themes.New(filepath.Join(dataDir, "themes"), web.Themes())

	renderer, err := page.New(web.Template(), web.Style(), web.EditStyle(), idx.Has)
	if err != nil {
		return err
	}
	srv, err := server.New(st, th, idx, renderer)
	if err != nil {
		return err
	}

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", addr, "data", dataDir)
		errc <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		slog.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
