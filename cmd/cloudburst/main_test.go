package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/turboBasic/cloudburst-cli/internal/app"
)

func TestRunCommandValidatesAndPrintsRunID(t *testing.T) {
	keyPath := writeKey(t)
	command := newRootCommand(app.Service{})
	output := &bytes.Buffer{}
	command.SetOut(output)
	command.SetArgs(validRunArgs(keyPath))
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Run ") || !strings.Contains(output.String(), "validated") {
		t.Fatalf("output = %q", output.String())
	}
}

func TestRunCommandRejectsInvalidInput(t *testing.T) {
	keyPath := writeKey(t)
	args := append(validRunArgs(keyPath), "--project", "bad/project?", "run")
	command := newRootCommand(app.Service{})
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
	return path
}
