package app

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

func TestPrepareRunAcceptsProfiles(t *testing.T) {
	keyPath := writeKey(t)
	tests := []struct {
		name     string
		provider provision.Provider
		profile  provision.Profile
		size     string
		market   provision.Market
		location string
	}{
		{name: "AWS Spot", provider: provision.AWS, profile: provision.AWSSpot, size: "m9g.4xlarge", market: provision.Spot, location: "eu-central-1"},
		{name: "AWS On-Demand", provider: provision.AWS, profile: provision.AWSOnDemand, size: "m9g.4xlarge", market: provision.OnDemand, location: "eu-central-1"},
		{name: "Hetzner", provider: provision.Hetzner, profile: provision.HetznerCPX62, size: "CPX62", location: "fsn1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prepared, err := (Service{}).PrepareRun(validRequest(tt.provider, tt.profile, keyPath))
			if err != nil {
				t.Fatal(err)
			}
			if prepared.Run.Size != tt.size || prepared.Run.Market != tt.market || prepared.Run.Location != tt.location {
				t.Fatalf("prepared run = %#v", prepared.Run)
			}
		})
	}
}

func TestPrepareRunRejectsInvalidInputs(t *testing.T) {
	keyPath := writeKey(t)
	tests := []struct {
		name    string
		request RunRequest
	}{
		{name: "missing provider", request: validRequest("", provision.AWSSpot, keyPath)},
		{name: "missing profile", request: validRequest(provision.AWS, "", keyPath)},
		{name: "unsupported profile", request: validRequest(provision.AWS, provision.HetznerCPX62, keyPath)},
		{name: "malformed project", request: withProject(validRequest(provision.AWS, provision.AWSSpot, keyPath), "owner/repo?")},
		{name: "malformed branch", request: withBranch(validRequest(provision.AWS, provision.AWSSpot, keyPath), "bad..branch")},
		{name: "missing SSH key", request: withSSHKey(validRequest(provision.AWS, provision.AWSSpot, keyPath), "")},
		{name: "malformed SSH key", request: withSSHKey(validRequest(provision.AWS, provision.AWSSpot, keyPath), writeKeyContents(t, "private key"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := (Service{}).PrepareRun(tt.request); err == nil {
				t.Fatal("PrepareRun() accepted invalid input")
			}
		})
	}
}

func TestPrepareRunLocationOverride(t *testing.T) {
	request := validRequest(provision.AWS, provision.AWSSpot, writeKey(t))
	request.Location = "us-east-1"
	prepared, err := (Service{}).PrepareRun(request)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Run.Location != "us-east-1" {
		t.Fatalf("Location = %q, want us-east-1", prepared.Run.Location)
	}
}

func validRequest(provider provision.Provider, profile provision.Profile, keyPath string) RunRequest {
	return RunRequest{Provider: provider, Profile: profile, Project: "owner/repo", Branch: "main", SSHKeyPath: keyPath}
}

func withProject(request RunRequest, project string) RunRequest {
	request.Project = project
	return request
}

func withBranch(request RunRequest, branch string) RunRequest {
	request.Branch = branch
	return request
}

func withSSHKey(request RunRequest, path string) RunRequest {
	request.SSHKeyPath = path
	return request
}

func writeKey(t *testing.T) string {
	t.Helper()
	return writeKeyContents(t, testPublicKey()+" test-key\n")
}

func writeKeyContents(t *testing.T, key string) string {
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
