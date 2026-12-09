package main

import (
	"errors"

	"github.com/spf13/cobra"
)

// Exit codes: 0 nothing found, 1 impact found, 2 usage or input error.
const (
	exitUsage = 2
)

// exitError carries a specific exit code out of a command.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }

func (e *exitError) Unwrap() error { return e.err }

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "faultline",
		Short:         "Find which API endpoints a Postgres migration will break",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newCheckCmd())
	return root
}

func newCheckCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "check <migration.sql>",
		Short: "Report endpoints affected by a migration (not implemented yet)",
		RunE: func(_ *cobra.Command, _ []string) error {
			return &exitError{code: exitUsage, err: errors.New("check: not implemented")}
		},
	}
}
