package app

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

type RunRequest struct {
	Provider          provision.Provider
	Profile           provision.Profile
	Project           string
	Branch            string
	Location          string
	SSHKeyPath        string
	SSHPrivateKeyPath string
}

type PreparedRun struct {
	Run     provision.Run
	Project string
	Branch  string
}

type Service struct {
	ProviderFactory func(provision.Provider) (provision.ProviderClient, error)
	SSHChecker      provision.SSHReadinessChecker
}

func (Service) PrepareRun(request RunRequest) (PreparedRun, error) {
	if !validProject(request.Project) {
		return PreparedRun{}, errors.New("--project must be owner/repository")
	}
	if !validBranch(request.Branch) {
		return PreparedRun{}, errors.New("--branch must be a valid Git branch name")
	}
	if request.SSHKeyPath == "" {
		return PreparedRun{}, errors.New("--ssh-key is required")
	}
	keyBytes, err := os.ReadFile(request.SSHKeyPath)
	if err != nil {
		return PreparedRun{}, fmt.Errorf("read public SSH key: %w", err)
	}
	key := strings.TrimSpace(string(keyBytes))
	if err := validPublicKey(key); err != nil {
		return PreparedRun{}, fmt.Errorf("invalid public SSH key: %w", err)
	}
	run, err := provision.NewRun(request.Provider, request.Profile, request.Location)
	if err != nil {
		return PreparedRun{}, err
	}
	run.SSHKey = key
	return PreparedRun{Run: run, Project: request.Project, Branch: request.Branch}, nil
}

type RunResult struct {
	RunID string
	VM    provision.VM
}

// ProvisionRun creates a VM and returns only after the caller's key authenticates over SSH.
func (s Service) ProvisionRun(ctx context.Context, request RunRequest) (RunResult, error) {
	prepared, err := s.PrepareRun(request)
	if err != nil {
		return RunResult{}, err
	}
	privateKeyPath := request.SSHPrivateKeyPath
	if privateKeyPath == "" {
		if !strings.HasSuffix(request.SSHKeyPath, ".pub") {
			return RunResult{}, errors.New("--ssh-private-key is required when --ssh-key does not end in .pub")
		}
		privateKeyPath = strings.TrimSuffix(request.SSHKeyPath, ".pub")
	}
	privateKey, err := os.Stat(privateKeyPath)
	if err != nil {
		return RunResult{}, fmt.Errorf("read private SSH key path: %w", err)
	}
	if !privateKey.Mode().IsRegular() {
		return RunResult{}, errors.New("private SSH key path must be a regular file")
	}
	keyOutput, err := exec.CommandContext(ctx, "ssh-keygen", "-y", "-P", "", "-f", privateKeyPath).CombinedOutput()
	if err != nil {
		if details := strings.TrimSpace(string(keyOutput)); details != "" {
			return RunResult{}, fmt.Errorf("validate SSH private key without a passphrase: %s", details)
		}
		return RunResult{}, fmt.Errorf("validate SSH private key without a passphrase: %w", err)
	}
	if s.ProviderFactory == nil {
		return RunResult{}, errors.New("provider factory is not configured")
	}
	if s.SSHChecker == nil {
		return RunResult{}, errors.New("SSH readiness checker is not configured")
	}
	provider, err := s.ProviderFactory(prepared.Run.Provider)
	if err != nil {
		return RunResult{}, fmt.Errorf("initialize %s provider: %w", prepared.Run.Provider, err)
	}
	vm, err := provider.Create(ctx, prepared.Run)
	if err != nil {
		return RunResult{}, fmt.Errorf("provision VM: %w", err)
	}
	if err := s.SSHChecker.WaitSSH(ctx, vm, privateKeyPath); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		return RunResult{}, errors.Join(fmt.Errorf("wait for SSH readiness: %w", err), provider.Delete(cleanupCtx, vm))
	}
	return RunResult{RunID: prepared.Run.ID, VM: vm}, nil
}

func validProject(project string) bool {
	parts := strings.Split(project, "/")
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for _, r := range part {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
				continue
			}
			return false
		}
	}
	return true
}

func validBranch(branch string) bool {
	if branch == "" || branch == "@" || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") || strings.Contains(branch, "..") || strings.Contains(branch, "@{") || strings.ContainsAny(branch, " ~^:?*[]\\") {
		return false
	}
	for _, part := range strings.Split(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	for _, r := range branch {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validPublicKey(key string) error {
	fields := strings.Fields(key)
	if len(fields) < 2 || strings.ContainsAny(key, "\r\n") {
		return errors.New("expected a single OpenSSH public key line")
	}
	if !strings.HasPrefix(fields[0], "ssh-") && !strings.HasPrefix(fields[0], "ecdsa-") {
		return errors.New("unsupported key type")
	}
	blob, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		return fmt.Errorf("decode key data: %w", err)
	}
	if len(blob) < 4 {
		return errors.New("key data is too short")
	}
	typeLength := int(binary.BigEndian.Uint32(blob[:4]))
	if typeLength == 0 || typeLength > len(blob)-4 || string(blob[4:4+typeLength]) != fields[0] {
		return errors.New("key data does not match its key type")
	}
	return nil
}
