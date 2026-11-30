// Command wobin is the Go CLI client for the Wo Bin API.
// Full command set (config/set/month/year/range/bulk/whoami) lands in
// Wave 2b; this is the compiling root command scaffold.
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func main() {
	root := &cobra.Command{
		Use:   "wobin",
		Short: "Wo Bin CLI - record and report your work location via the Wo Bin API",
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	root.AddCommand(&cobra.Command{
		Use:   "config",
		Short: "configure the API URL and personal access token",
		RunE: func(cmd *cobra.Command, args []string) error {
			return fmt.Errorf("config: implemented in Wave 2b")
		},
	})
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
