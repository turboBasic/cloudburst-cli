package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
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
		if err := command.Run(); err == nil {
			return nil
		}
		if deadline.Err() != nil {
			return fmt.Errorf("SSH to %s@%s did not become ready: %w", vm.SSHUser, vm.Address, deadline.Err())
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-deadline.Done():
			timer.Stop()
			return fmt.Errorf("SSH to %s@%s did not become ready: %w", vm.SSHUser, vm.Address, deadline.Err())
		case <-timer.C:
		}
	}
}
