// mcp-arr serves the user's Sonarr and Radarr as MCP tools. It is configured
// by environment variables, see README.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/openplayx/mcp-arr/src/internal/arr"
	"github.com/openplayx/mcp-arr/src/internal/server"
)

var version = "dev"

// secret reads NAME, or the file named by NAME_FILE.
func secret(name string) (string, error) {
	if file := os.Getenv(name + "_FILE"); file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("%s_FILE cannot be read", name)
		}
		return strings.TrimSpace(string(raw)), nil
	}
	return strings.TrimSpace(os.Getenv(name)), nil
}

func client(name, prefix string) (*arr.Client, error) {
	address := os.Getenv(prefix + "_URL")
	if address == "" {
		return nil, nil
	}
	key, err := secret(prefix + "_API_KEY")
	if err != nil {
		return nil, err
	}
	return arr.NewClient(name, address, key)
}

func run() error {
	token, err := secret("MCP_TOKEN")
	if err != nil {
		return err
	}
	if len(token) < 16 {
		return errors.New("MCP_TOKEN must have at least 16 characters")
	}
	sonarr, err := client("Sonarr", "SONARR")
	if err != nil {
		return err
	}
	radarr, err := client("Radarr", "RADARR")
	if err != nil {
		return err
	}
	if sonarr == nil && radarr == nil {
		return errors.New("set SONARR_URL, RADARR_URL or both")
	}
	listen := os.Getenv("LISTEN")
	if listen == "" {
		listen = "127.0.0.1:8830"
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	lib := &arr.Library{Sonarr: sonarr, Radarr: radarr, MediaRoot: os.Getenv("MEDIA_ROOT")}
	srv := &http.Server{Addr: listen, Handler: server.New(lib, token, version, log), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(end)
	}()
	log.Info("listening", "address", listen, "version", version, "sonarr", sonarr != nil, "radarr", radarr != nil)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(version)
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "mcp-arr:", err)
		os.Exit(1)
	}
}
