package cmd

import (
	"context"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "rca-agent",
	Short: "Automated Root Cause Analysis generator for Kubernetes",
	Long: `rca-agent generates structured RCA (Root Cause Analysis) documents
from operator-provided fix descriptions using a local LLM.

It helps build institutional knowledge by capturing what went wrong,
what was fixed, and how to prevent recurrence.`,
	SilenceUsage:  true,
	SilenceErrors: true,
}

func Execute() error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	return rootCmd.ExecuteContext(ctx)
}
