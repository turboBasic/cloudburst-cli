package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/turboBasic/cloudburst-cli/internal/app"
	awsProvider "github.com/turboBasic/cloudburst-cli/internal/provider/aws"
	hetProvider "github.com/turboBasic/cloudburst-cli/internal/provider/hetzner"
	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := newRootCommand(newService).ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func newService(logger *slog.Logger) app.Service {
	return app.Service{
		ProviderFactory: func(provider provision.Provider) (provision.ProviderClient, error) {
			switch provider {
			case provision.AWS:
				return awsProvider.New(logger), nil
			case provision.Hetzner:
				return hetProvider.NewFromEnv()
			default:
				return nil, fmt.Errorf("unsupported provider %q", provider)
			}
		},
		SSHChecker: app.CommandSSHChecker{},
	}
}

func newRootCommand(serviceFactory func(*slog.Logger) app.Service) *cobra.Command {
	root := &cobra.Command{
		Use:           "cloudburst",
		Short:         "Run compute jobs on disposable VMs",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "Cloudburst is under development; see https://github.com/turboBasic/cloudburst-cli/")
			return err
		},
	}
	root.AddCommand(newRunCommand(serviceFactory))
	return root
}

type runFlags struct {
	provider      string
	profile       string
	project       string
	branch        string
	location      string
	sshKey        string
	sshPrivateKey string
	logLevel      string
	logFormat     string
}

func newRunCommand(serviceFactory func(*slog.Logger) app.Service) *cobra.Command {
	flags := &runFlags{}
	command := &cobra.Command{
		Use:   "run",
		Short: "Provision an SSH-ready VM for a job",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			logger, err := newLogger(flags.logLevel, flags.logFormat, cmd.OutOrStdout())
			if err != nil {
				return err
			}
			result, err := serviceFactory(logger).ProvisionRun(cmd.Context(), app.RunRequest{
				Provider:          provision.Provider(flags.provider),
				Profile:           provision.Profile(flags.profile),
				Project:           flags.project,
				Branch:            flags.branch,
				Location:          flags.location,
				SSHKeyPath:        flags.sshKey,
				SSHPrivateKeyPath: flags.sshPrivateKey,
			})
			if err != nil {
				return err
			}
			logger.Info(fmt.Sprintf("Run %s ready: ssh %s@%s", result.RunID, result.VM.SSHUser, result.VM.Address),
				"run_id", result.RunID,
				"provider", flags.provider,
				"profile", flags.profile,
				"location", result.VM.Location,
			)
			return nil
		},
	}
	command.Flags().StringVar(&flags.provider, "provider", "", "Cloud provider: aws or hetzner")
	command.Flags().StringVar(&flags.profile, "profile", "", "VM profile")
	command.Flags().StringVar(&flags.project, "project", "", "GitHub project in owner/repository form")
	command.Flags().StringVar(&flags.branch, "branch", "main", "Git branch to run")
	command.Flags().StringVar(&flags.location, "location", "", "Provider region or location")
	command.Flags().StringVar(&flags.sshKey, "ssh-key", "", "Path to your public SSH key")
	command.Flags().StringVar(&flags.sshPrivateKey, "ssh-private-key", "", "Path to the private key paired with --ssh-key (defaults to the .pub sibling)")
	command.Flags().StringVar(&flags.logLevel, "log-level", "info", "Logging level: info shows the final result; debug includes AWS API calls")
	command.Flags().StringVar(&flags.logFormat, "log-format", "text", "Logging format: text or json")
	return command
}

func newLogger(level, format string, output io.Writer) (*slog.Logger, error) {
	options := &slog.HandlerOptions{Level: slog.LevelInfo}
	if level == "debug" {
		options.Level = slog.LevelDebug
	} else if level != "info" {
		return nil, fmt.Errorf("unsupported log level %q (want info or debug)", level)
	}

	var handler slog.Handler
	switch format {
	case "text":
		handler = slog.NewTextHandler(output, options)
	case "json":
		handler = slog.NewJSONHandler(output, options)
	default:
		return nil, fmt.Errorf("unsupported log format %q (want text or json)", format)
	}
	return slog.New(handler), nil
}
