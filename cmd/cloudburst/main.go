package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/turboBasic/cloudburst-cli/internal/app"
	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

func main() {
	if err := newRootCommand(app.Service{}).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func newRootCommand(service app.Service) *cobra.Command {
	root := &cobra.Command{
		Use:           "cloudburst",
		Short:         "Run compute jobs on disposable VMs",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "Cloudburst is under development; see https://github.com/turboBasic/cloudburst-cli/issues/1")
			return err
		},
	}
	root.AddCommand(newRunCommand(service))
	return root
}

type runFlags struct {
	provider string
	profile  string
	project  string
	branch   string
	location string
	sshKey   string
}

func newRunCommand(service app.Service) *cobra.Command {
	flags := &runFlags{}
	command := &cobra.Command{
		Use:   "run",
		Short: "Provision an SSH-ready VM for a job",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			prepared, err := service.PrepareRun(app.RunRequest{
				Provider:   provision.Provider(flags.provider),
				Profile:    provision.Profile(flags.profile),
				Project:    flags.project,
				Branch:     flags.branch,
				Location:   flags.location,
				SSHKeyPath: flags.sshKey,
			})
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Run %s validated; VM provisioning is not available yet.\n", prepared.Run.ID)
			return err
		},
	}
	command.Flags().StringVar(&flags.provider, "provider", "", "Cloud provider: aws or hetzner")
	command.Flags().StringVar(&flags.profile, "profile", "", "VM profile")
	command.Flags().StringVar(&flags.project, "project", "", "GitHub project in owner/repository form")
	command.Flags().StringVar(&flags.branch, "branch", "", "Git branch to run")
	command.Flags().StringVar(&flags.location, "location", "", "Provider region or location")
	command.Flags().StringVar(&flags.sshKey, "ssh-key", "", "Path to your public SSH key")
	return command
}
