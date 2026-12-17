// Command wobin-server runs the Wo Bin web application and JSON API.
// Subcommands: serve (default) starts the HTTP server; reset-password
// resets an account's password directly on the box (no email in v1).
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"wobin/internal/server"
	"wobin/internal/server/store"

	_ "time/tzdata" // embed zone data for the static image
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
		resetPassword(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q (try: serve, reset-password)\n", os.Args[1])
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

	// Graceful shutdown so Docker/systemd restarts never interrupt a
	// WAL checkpoint mid-write.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	hs := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,  // slowloris guard
		ReadTimeout:       60 * time.Second, // generous: CSV uploads are capped separately
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	// Serve errors travel back to main: a bind failure (port in use, bad
	// address) must exit nonzero so systemd/Docker notice, not look clean.
	served := make(chan error, 1)
	go func() {
		slog.Info("wobin-server listening", "addr", cfg.Addr, "db", cfg.DBPath)
		served <- hs.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := hs.Shutdown(shutdownCtx); err != nil {
			slog.Error("graceful shutdown failed", "err", err)
			os.Exit(1)
		}
	case err := <-served:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server stopped", "err", err)
			os.Exit(1)
		}
	}
}

// resetPassword sets a new password for an account, prompted on the box.
// Usage: wobin-server reset-password --email someone@example.com
func resetPassword(args []string) {
	fs := flag.NewFlagSet("reset-password", flag.ExitOnError)
	email := fs.String("email", "", "email of the account to reset")
	_ = fs.Parse(args)
	if *email == "" {
		fmt.Fprintln(os.Stderr, "usage: wobin-server reset-password --email someone@example.com")
		os.Exit(2)
	}

	cfg := server.ConfigFromEnv()
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		slog.Error("open db", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	ctx := context.Background()
	u, err := st.UserByEmail(ctx, *email)
	if err != nil {
		slog.Error("lookup user", "err", err)
		os.Exit(1)
	}
	if u == nil {
		fmt.Fprintf(os.Stderr, "no account with email %q\n", strings.ToLower(strings.TrimSpace(*email)))
		os.Exit(1)
	}

	password, err := readPasswordTwice()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		slog.Error("hash password", "err", err)
		os.Exit(1)
	}
	if err := st.UpdatePassword(ctx, u.ID, string(hash)); err != nil {
		slog.Error("update password", "err", err)
		os.Exit(1)
	}
	fmt.Printf("password updated for %s\n", u.Email)
}

// readPasswordTwice prompts for a new password (hidden when the terminal
// supports it) and requires it to be typed identically twice.
func readPasswordTwice() (string, error) {
	pw1, err := promptPassword("New password: ")
	if err != nil {
		return "", err
	}
	if len(pw1) < 8 {
		return "", fmt.Errorf("password must be at least 8 characters")
	}
	if len(pw1) > 72 {
		return "", fmt.Errorf("password must be at most 72 characters")
	}
	pw2, err := promptPassword("Repeat password: ")
	if err != nil {
		return "", err
	}
	if pw1 != pw2 {
		return "", fmt.Errorf("passwords do not match")
	}
	return pw1, nil
}

func promptPassword(prompt string) (string, error) {
	fmt.Print(prompt)
	if term.IsTerminal(int(syscall.Stdin)) {
		b, err := term.ReadPassword(int(syscall.Stdin))
		fmt.Println()
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	// Non-interactive (piped) stdin: plain line read.
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
