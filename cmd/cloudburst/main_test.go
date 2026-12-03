package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/turboBasic/cloudburst-cli/internal/app"
	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

func TestRunCommandPrintsEndpointAfterSSHReadiness(t *testing.T) {
	keyPath := writeKey(t)
	provider := &commandProvider{}
	checker := &commandSSHChecker{}
	service := app.Service{
		ProviderFactory: func(provision.Provider) (provision.ProviderClient, error) { return provider, nil },
		SSHChecker:      checker,
	}
	command := newRootCommand(func(*slog.Logger) app.Service { return service })
	output := &bytes.Buffer{}
	command.SetOut(output)
	command.SetArgs(validRunArgs(keyPath))
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Run ") || !strings.Contains(output.String(), "ready: ssh ubuntu@198.51.100.20") || !checker.called {
		t.Fatalf("output = %q", output.String())
	}
}

func TestRunCommandRejectsInvalidInput(t *testing.T) {
	keyPath := writeKey(t)
	args := append(validRunArgs(keyPath), "--project", "bad/project?", "run")
	command := newRootCommand(func(*slog.Logger) app.Service { return app.Service{} })
	command.SetArgs(args)
	if err := command.Execute(); err == nil {
		t.Fatal("command accepted an invalid project")
	}
}

func validRunArgs(keyPath string) []string {
	return []string{
		"run", "--provider", "aws", "--profile", "aws-spot",
		"--project", "owner/repo", "--branch", "main", "--ssh-key", keyPath,
	}
}

func writeKey(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "id.pub")
	if err := os.WriteFile(path, []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExlZ2l0aW1hdGVLZXlNYXRlcmlhbA== test-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "id"), []byte("private key"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type commandProvider struct{}

func (commandProvider) Create(_ context.Context, run provision.Run) (provision.VM, error) {
	return provision.VM{ID: "vm-1", RunID: run.ID, Location: run.Location, Address: "198.51.100.20", SSHUser: "ubuntu"}, nil
}

func (commandProvider) Delete(context.Context, provision.VM) error { return nil }

type commandSSHChecker struct {
	called bool
}

func (c *commandSSHChecker) WaitSSH(context.Context, provision.VM, string) error {
	c.called = true
	return nil
}
