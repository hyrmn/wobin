// Command wobin-server runs the Wo Bin web application and JSON API.
// Subcommands: serve (default) starts the HTTP server; reset-password
// resets an account's password directly on the box (no email in v1).
package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"wobin/internal/server"
)

func main() {
	if len(os.Args) < 2 {
		serve()
		return
	}
	switch os.Args[1] {
	case "serve":
		serve()
	case "reset-password":
		fmt.Println("reset-password: implemented in Wave 2")
		os.Exit(1)
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q (try: serve)\n", os.Args[1])
		os.Exit(2)
	}
}

func serve() {
	cfg := server.ConfigFromEnv()
	srv, err := server.New(cfg)
	if err != nil {
		slog.Error("startup failed", "err", err)
		os.Exit(1)
	}
	defer srv.Close()

	slog.Info("wobin-server listening", "addr", cfg.Addr, "db", cfg.DBPath)
	if err := http.ListenAndServe(cfg.Addr, srv.Handler()); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
