// Command wobin is the Go CLI client for the Wo Bin API (see docs/decisions.md
// D-15). Configuration: WOBIN_URL/WOBIN_TOKEN env overrides, persisted
// defaults at os.UserConfigDir()/wobin/config.json.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"wobin/internal/client"
)

func main() {
	root := &cobra.Command{
		Use:   "wobin",
		Short: "Wo Bin CLI - record and report your work location via the Wo Bin API",
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	root.AddCommand(
		cmdConfig(),
		cmdWhoami(),
		cmdSet(),
		cmdMonth(),
		cmdYear(),
		cmdRange(),
		cmdBulk(),
	)
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// ---------------------------------------------------------------------------
// Configuration

// configFile persists {url, token} between runs.
type configFile struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cannot find user config dir: %w", err)
	}
	return filepath.Join(dir, "wobin", "config.json"), nil
}

func loadConfigFile() (configFile, error) {
	var cfg configFile
	path, err := configPath()
	if err != nil {
		return cfg, err
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// resolveConfig merges the saved config file with WOBIN_URL/WOBIN_TOKEN env
// overrides (env wins).
func resolveConfig() (url, token string, err error) {
	cfg, err := loadConfigFile()
	if err != nil {
		return "", "", err
	}
	url, token = cfg.URL, cfg.Token
	if v := os.Getenv("WOBIN_URL"); v != "" {
		url = v
	}
	if v := os.Getenv("WOBIN_TOKEN"); v != "" {
		token = v
	}
	if url == "" || token == "" {
		return "", "", fmt.Errorf("no configuration: run `wobin config --url URL --token TOKEN` or set WOBIN_URL and WOBIN_TOKEN")
	}
	return url, token, nil
}

func mustClient() (*client.Client, error) {
	url, token, err := resolveConfig()
	if err != nil {
		return nil, err
	}
	return client.New(url, token), nil
}

// ---------------------------------------------------------------------------
// wobin config

func cmdConfig() *cobra.Command {
	var url, token string
	cmd := &cobra.Command{
		Use:   "config",
		Short: "save the API URL and personal access token",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfigFile()
			if err != nil {
				return err
			}
			if url != "" {
				cfg.URL = url
			}
			if token == "" && cfg.Token == "" {
				// Prefer stdin over argv: tokens in process arguments leak via
				// ps and shell history. Env (WOBIN_TOKEN) is also safe.
				fmt.Fprint(os.Stderr, "Personal access token (input hidden when run in a terminal): ")
				var line string
				if _, err := fmt.Fscanln(os.Stdin, &line); err != nil || strings.TrimSpace(line) == "" {
					return fmt.Errorf("no token given: pass --token, WOBIN_TOKEN, or type it on stdin")
				}
				token = strings.TrimSpace(line)
			}
			if token != "" {
				cfg.Token = token
			}
			if cfg.URL == "" || cfg.Token == "" {
				return fmt.Errorf("both --url and --token are needed the first time")
			}
			path, err := configPath()
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			b, _ := json.MarshalIndent(cfg, "", "  ")
			if err := os.WriteFile(path, b, 0o600); err != nil {
				return err
			}
			fmt.Printf("saved configuration to %s\n", path)
			return nil
		},
	}
	cmd.Flags().StringVar(&url, "url", "", "API base URL (overrides saved value)")
	cmd.Flags().StringVar(&token, "token", "", "personal access token (overrides saved value); omit to read from stdin")
	return cmd
}

// ---------------------------------------------------------------------------
// wobin whoami

func cmdWhoami() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "check the configured token against the server",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := mustClient()
			if err != nil {
				return err
			}
			u, err := c.Whoami()
			if err != nil {
				return err
			}
			fmt.Printf("id %d  %s", u.ID, u.Email)
			if u.Name != "" {
				fmt.Printf("  (%s)", u.Name)
			}
			fmt.Println()
			return nil
		},
	}
}
