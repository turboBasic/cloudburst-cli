package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

// CommandSSHChecker waits until OpenSSH authenticates with the caller's private key.
type CommandSSHChecker struct{}

func (CommandSSHChecker) WaitSSH(ctx context.Context, vm provision.VM, privateKeyPath string) error {
	if _, err := exec.LookPath("ssh"); err != nil {
		return fmt.Errorf("find ssh executable: %w", err)
	}
	knownHosts, err := os.CreateTemp("", "cloudburst-known-hosts-*")
	if err != nil {
		return fmt.Errorf("create temporary SSH host-key file: %w", err)
	}
	knownHostsPath := knownHosts.Name()
	if err := knownHosts.Close(); err != nil {
		_ = os.Remove(knownHostsPath)
		return fmt.Errorf("close temporary SSH host-key file: %w", err)
	}
	defer func() { _ = os.Remove(knownHostsPath) }()
	deadline, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var lastError string
	for {
		command := exec.CommandContext(deadline, "ssh",
			"-i", privateKeyPath,
			"-o", "BatchMode=yes",
			"-o", "StrictHostKeyChecking=accept-new",
			"-o", "UserKnownHostsFile="+knownHostsPath,
			"-o", "ConnectTimeout=5",
			vm.SSHUser+"@"+vm.Address,
			"true",
		)
		output, err := command.CombinedOutput()
		if err == nil {
			return nil
		}
		lastError = strings.TrimSpace(string(output))
		if lastError == "" {
			lastError = err.Error()
		}
		if deadline.Err() != nil {
			return fmt.Errorf("SSH to %s@%s did not become ready: %w (last attempt: %s)", vm.SSHUser, vm.Address, deadline.Err(), lastError)
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-deadline.Done():
			timer.Stop()
			return fmt.Errorf("SSH to %s@%s did not become ready: %w (last attempt: %s)", vm.SSHUser, vm.Address, deadline.Err(), lastError)
		case <-timer.C:
		}
	}
}
