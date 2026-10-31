package main

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

type runOptions struct {
	Run        provision.Run
	Project    string
	Branch     string
	SSHKeyPath string
	SSHKey     string
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "run" {
		if err := run(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}
	fmt.Println("Cloudburst is under development; see https://github.com/turboBasic/cloudburst-cli/issues/1")
}

func run(args []string) error {
	options, err := parseRunArgs(args)
	if err != nil {
		return err
	}
	return fmt.Errorf("run %s validated; VM provisioning is not available yet", options.Run.ID)
}

func parseRunArgs(args []string) (runOptions, error) {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	provider := flags.String("provider", "", "cloud provider (aws or hetzner)")
	profile := flags.String("profile", "", "VM profile")
	project := flags.String("project", "", "GitHub project in owner/repository form")
	branch := flags.String("branch", "", "Git branch to run")
	location := flags.String("location", "", "provider region or location")
	keyPath := flags.String("ssh-key", "", "path to your public SSH key")
	if err := flags.Parse(args); err != nil {
		return runOptions{}, err
	}
	if flags.NArg() != 0 {
		return runOptions{}, errors.New("run does not accept positional arguments")
	}
	if *provider == "" || *profile == "" {
		return runOptions{}, errors.New("--provider and --profile are required")
	}
	if !validProject(*project) {
		return runOptions{}, errors.New("--project must be owner/repository")
	}
	if !validBranch(*branch) {
		return runOptions{}, errors.New("--branch must be a valid Git branch name")
	}
	if *keyPath == "" {
		return runOptions{}, errors.New("--ssh-key is required")
	}
	keyBytes, err := os.ReadFile(*keyPath)
	if err != nil {
		return runOptions{}, fmt.Errorf("read public SSH key: %w", err)
	}
	key := strings.TrimSpace(string(keyBytes))
	if err := validPublicKey(key); err != nil {
		return runOptions{}, fmt.Errorf("invalid public SSH key: %w", err)
	}
	run, err := provision.NewRun(provision.Provider(*provider), provision.Profile(*profile), *location)
	if err != nil {
		return runOptions{}, err
	}
	return runOptions{Run: run, Project: *project, Branch: *branch, SSHKeyPath: *keyPath, SSHKey: key}, nil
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
