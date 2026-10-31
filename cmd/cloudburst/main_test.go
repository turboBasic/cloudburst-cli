package main

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

func TestParseRunArgsAcceptsSupportedProfiles(t *testing.T) {
	keyPath := writeKey(t, testPublicKey()+" test-key\n")
	tests := []struct {
		provider string
		profile  string
	}{
		{provider: "aws", profile: "aws-spot"},
		{provider: "aws", profile: "aws-on-demand"},
		{provider: "hetzner", profile: "hetzner-cpx62"},
	}
	for _, tt := range tests {
		t.Run(tt.profile, func(t *testing.T) {
			options, err := parseRunArgs(runArgs(tt.provider, tt.profile, "owner/repo", "feature/run", keyPath))
			if err != nil {
				t.Fatal(err)
			}
			if options.Run.Provider != provision.Provider(tt.provider) || options.Run.Profile != provision.Profile(tt.profile) {
				t.Fatalf("selected run = %#v", options.Run)
			}
			if options.Project != "owner/repo" || options.Branch != "feature/run" || options.SSHKey != testPublicKey()+" test-key" {
				t.Fatalf("parsed options = %#v", options)
			}
		})
	}
}

func TestParseRunArgsRejectsInvalidInput(t *testing.T) {
	keyPath := writeKey(t, testPublicKey()+" test-key\n")
	tests := []struct {
		name string
		args []string
	}{
		{name: "missing provider", args: runArgs("", "aws-spot", "owner/repo", "main", keyPath)},
		{name: "missing profile", args: runArgs("aws", "", "owner/repo", "main", keyPath)},
		{name: "malformed project", args: runArgs("aws", "aws-spot", "owner", "main", keyPath)},
		{name: "project with invalid characters", args: runArgs("aws", "aws-spot", "owner/repo?", "main", keyPath)},
		{name: "malformed branch", args: runArgs("aws", "aws-spot", "owner/repo", "bad..branch", keyPath)},
		{name: "branch with invalid characters", args: runArgs("aws", "aws-spot", "owner/repo", "bad]branch", keyPath)},
		{name: "missing key", args: runArgs("aws", "aws-spot", "owner/repo", "main", "")},
		{name: "malformed key", args: runArgs("aws", "aws-spot", "owner/repo", "main", writeKey(t, "private key"))},
		{name: "malformed key data", args: runArgs("aws", "aws-spot", "owner/repo", "main", writeKey(t, "ssh-ed25519 Zm9v"))},
		{name: "unsupported profile", args: runArgs("aws", "hetzner-cpx62", "owner/repo", "main", keyPath)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseRunArgs(tt.args); err == nil {
				t.Fatal("parseRunArgs() accepted invalid input")
			}
		})
	}
}

func TestParseRunArgsLocationOverride(t *testing.T) {
	keyPath := writeKey(t, testPublicKey()+" test-key\n")
	args := append(runArgs("aws", "aws-spot", "owner/repo", "main", keyPath), "--location", "us-east-1")
	options, err := parseRunArgs(args)
	if err != nil {
		t.Fatal(err)
	}
	if options.Run.Location != "us-east-1" {
		t.Fatalf("Location = %q, want us-east-1", options.Run.Location)
	}
}

func runArgs(provider, profile, project, branch, keyPath string) []string {
	args := []string{"--project", project, "--branch", branch, "--ssh-key", keyPath}
	if provider != "" {
		args = append(args, "--provider", provider)
	}
	if profile != "" {
		args = append(args, "--profile", profile)
	}
	return args
}

func writeKey(t *testing.T, key string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "id.pub")
	if err := os.WriteFile(path, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func testPublicKey() string {
	keyType := "ssh-ed25519"
	blob := make([]byte, 4+len(keyType)+32)
	binary.BigEndian.PutUint32(blob, uint32(len(keyType)))
	copy(blob[4:], keyType)
	return keyType + " " + base64.StdEncoding.EncodeToString(blob)
}
