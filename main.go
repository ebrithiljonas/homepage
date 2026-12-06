// Command homepage serves a fast, editable page that lists self-hosted sites.
//
// Configuration (environment variables):
//
//	ADDR        listen address            (default ":8080")
//	DATA_DIR    holds data.json, themes/ and uploaded icons/  (default "data")
//	ICONS_DIR   bundled SVG icons         (default "icons")
//
// `homepage healthcheck` exits 0 if a running instance answers on ADDR.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ebrithiljonas/homepage/internal/icons"
	"github.com/ebrithiljonas/homepage/internal/page"
	"github.com/ebrithiljonas/homepage/internal/server"
	"github.com/ebrithiljonas/homepage/internal/store"
	"github.com/ebrithiljonas/homepage/internal/themes"
	"github.com/ebrithiljonas/homepage/web"
)

func main() {
	// `homepage healthcheck` is used by the container HEALTHCHECK, since the
	// final image has no shell or curl.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(env("ADDR", ":8080")); err != nil {
			fmt.Fprintln(os.Stderr, "unhealthy:", err)
			os.Exit(1)
		}
		return
	}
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
	idx := icons.Load(iconsDir, filepath.Join(dataDir, "icons"))
	th := themes.New(filepath.Join(dataDir, "themes"), web.Themes())

	renderer, err := page.New(web.Template(), web.Style(), web.EditStyle(), idx.URL)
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

func healthcheck(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
