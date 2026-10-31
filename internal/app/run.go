package app

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

type RunRequest struct {
	Provider   provision.Provider
	Profile    provision.Profile
	Project    string
	Branch     string
	Location   string
	SSHKeyPath string
}

type PreparedRun struct {
	Run     provision.Run
	Project string
	Branch  string
	SSHKey  string
}

type Service struct{}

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
	return PreparedRun{Run: run, Project: request.Project, Branch: request.Branch, SSHKey: key}, nil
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
