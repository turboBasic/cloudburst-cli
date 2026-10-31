package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

func TestCommandSSHCheckerUsesPrivateKeyAndSSHEndpoint(t *testing.T) {
	dir := t.TempDir()
	argsPath := filepath.Join(dir, "args")
	sshPath := filepath.Join(dir, "ssh")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + argsPath + "\"\n"
	if err := os.WriteFile(sshPath, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	privateKeyPath := filepath.Join(dir, "id_ed25519")
	vm := provision.VM{Address: "198.51.100.20", SSHUser: "ubuntu"}
	if err := (CommandSSHChecker{}).WaitSSH(context.Background(), vm, privateKeyPath); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	arguments := string(args)
	if !strings.Contains(arguments, "-i\n"+privateKeyPath+"\n") || !strings.Contains(arguments, "UserKnownHostsFile=") || !strings.Contains(arguments, "ubuntu@198.51.100.20\ntrue\n") {
		t.Fatalf("ssh arguments = %q", arguments)
	}
	for _, argument := range strings.Split(arguments, "\n") {
		if strings.HasPrefix(argument, "UserKnownHostsFile=") {
			if _, err := os.Stat(strings.TrimPrefix(argument, "UserKnownHostsFile=")); !os.IsNotExist(err) {
				t.Fatalf("temporary known-hosts file was not removed: %v", err)
			}
		}
	}
}
