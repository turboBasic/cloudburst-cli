package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

func TestProvisionRunWaitsForSSHAndRollsBackOnFailure(t *testing.T) {
	for _, test := range []struct {
		name       string
		sshErr     error
		wantDelete bool
	}{
		{name: "ready", wantDelete: false},
		{name: "readiness failure", sshErr: errors.New("SSH failed"), wantDelete: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := requestWithPrivateKey(t)
			provider := &fakeProvider{}
			checker := &fakeSSHChecker{err: test.sshErr}
			service := Service{
				ProviderFactory: func(provision.Provider) (provision.ProviderClient, error) { return provider, nil },
				SSHChecker:      checker,
			}
			result, err := service.ProvisionRun(context.Background(), request)
			if test.sshErr != nil {
				if !errors.Is(err, test.sshErr) || result != (RunResult{}) {
					t.Fatalf("ProvisionRun() = %#v, %v", result, err)
				}
			} else if err != nil || result.VM.Address != "198.51.100.20" || result.RunID == "" {
				t.Fatalf("ProvisionRun() = %#v, %v", result, err)
			}
			if !provider.created || provider.deleted != test.wantDelete || !checker.called || checker.privateKeyPath != request.SSHPrivateKeyPath {
				t.Fatalf("provider/checker state: created=%t deleted=%t checker=%#v", provider.created, provider.deleted, checker)
			}
		})
	}
}

func TestProvisionRunRejectsMissingPrivateKeyBeforeProvisioning(t *testing.T) {
	request := requestWithPrivateKey(t)
	request.SSHPrivateKeyPath = filepath.Join(t.TempDir(), "missing-key")
	provider := &fakeProvider{}
	service := Service{ProviderFactory: func(provision.Provider) (provision.ProviderClient, error) { return provider, nil }, SSHChecker: &fakeSSHChecker{}}
	if _, err := service.ProvisionRun(context.Background(), request); err == nil {
		t.Fatal("ProvisionRun() accepted a missing private key")
	}
	if provider.created {
		t.Fatal("ProvisionRun() created a VM before checking the private key path")
	}
}

func TestProvisionRunRollsBackAfterCallerCancels(t *testing.T) {
	request := requestWithPrivateKey(t)
	provider := &fakeProvider{}
	service := Service{
		ProviderFactory: func(provision.Provider) (provision.ProviderClient, error) { return provider, nil },
		SSHChecker:      &fakeSSHChecker{err: context.Canceled},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.ProvisionRun(ctx, request); !errors.Is(err, context.Canceled) {
		t.Fatalf("ProvisionRun() error = %v", err)
	}
	if !provider.deleted || provider.deleteContextErr != nil {
		t.Fatalf("rollback: deleted=%t delete context error=%v", provider.deleted, provider.deleteContextErr)
	}
}

func requestWithPrivateKey(t *testing.T) RunRequest {
	t.Helper()
	publicKeyPath := writeKey(t)
	privateKeyPath := filepath.Join(filepath.Dir(publicKeyPath), "id")
	if err := os.WriteFile(privateKeyPath, []byte("test private key path"), 0o600); err != nil {
		t.Fatal(err)
	}
	request := validRequest(provision.AWS, provision.AWSSpot, publicKeyPath)
	request.SSHPrivateKeyPath = privateKeyPath
	return request
}

type fakeProvider struct {
	created          bool
	deleted          bool
	deleteContextErr error
}

func (f *fakeProvider) Create(_ context.Context, run provision.Run) (provision.VM, error) {
	f.created = true
	return provision.VM{ID: "vm-1", RunID: run.ID, Location: run.Location, Address: "198.51.100.20", SSHUser: "ubuntu"}, nil
}

func (f *fakeProvider) Delete(ctx context.Context, _ provision.VM) error {
	f.deleted = true
	f.deleteContextErr = ctx.Err()
	return nil
}

type fakeSSHChecker struct {
	called         bool
	privateKeyPath string
	err            error
}

func (f *fakeSSHChecker) WaitSSH(_ context.Context, _ provision.VM, privateKeyPath string) error {
	f.called = true
	f.privateKeyPath = privateKeyPath
	return f.err
}
