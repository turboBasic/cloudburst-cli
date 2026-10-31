package hetzner

import (
	"context"
	"errors"
	"net"
	"reflect"
	"testing"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

func TestCreateConfiguresCPX62SSHServer(t *testing.T) {
	api := &fakeAPI{}
	adapter := newAdapter(api)
	run := newRun(t)

	vm, err := adapter.Create(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	if vm.ID != "44" || vm.RunID != run.ID || vm.Address != "203.0.113.4" || vm.SSHUser != "root" {
		t.Fatalf("VM = %#v", vm)
	}
	if api.serverOptions.ServerType.Name != "CPX62" || api.serverOptions.Image.Name != ubuntuImage || api.serverOptions.Image.Architecture != hcloud.ArchitectureX86 {
		t.Fatalf("server type/image = %#v / %#v", api.serverOptions.ServerType, api.serverOptions.Image)
	}
	if api.serverTypeName != "CPX62" || api.locationName != "fsn1" || api.imageName != ubuntuImage || api.imageArchitecture != hcloud.ArchitectureX86 {
		t.Fatalf("resolved type/location/image = %q / %q / %q (%q)", api.serverTypeName, api.locationName, api.imageName, api.imageArchitecture)
	}
	if api.serverOptions.Location.Name != "fsn1" || len(api.serverOptions.SSHKeys) != 1 || api.serverOptions.SSHKeys[0].ID != 42 {
		t.Fatalf("location/key = %#v / %#v", api.serverOptions.Location, api.serverOptions.SSHKeys)
	}
	if api.serverOptions.PublicNet == nil || !api.serverOptions.PublicNet.EnableIPv4 || api.serverOptions.PublicNet.EnableIPv6 {
		t.Fatalf("public network = %#v", api.serverOptions.PublicNet)
	}
	if len(api.serverOptions.Firewalls) != 1 || api.serverOptions.Firewalls[0].Firewall.ID != 43 || api.serverOptions.UserData != "" {
		t.Fatalf("firewall/user data = %#v / %q", api.serverOptions.Firewalls, api.serverOptions.UserData)
	}
	if !reflect.DeepEqual(api.serverOptions.Labels, run.Tags()) || !reflect.DeepEqual(api.firewallOptions.Labels, run.Tags()) {
		t.Fatalf("server/firewall labels = %v / %v", api.serverOptions.Labels, api.firewallOptions.Labels)
	}
	if len(api.firewallOptions.Rules) != 1 {
		t.Fatalf("firewall rules = %#v", api.firewallOptions.Rules)
	}
	rule := api.firewallOptions.Rules[0]
	if rule.Direction != hcloud.FirewallRuleDirectionIn || rule.Protocol != hcloud.FirewallRuleProtocolTCP || rule.Port == nil || *rule.Port != "22" {
		t.Fatalf("SSH firewall rule = %#v", rule)
	}
	if len(rule.SourceIPs) != 2 || rule.SourceIPs[0].String() != "0.0.0.0/0" || rule.SourceIPs[1].String() != "::/0" {
		t.Fatalf("SSH source IPs = %#v", rule.SourceIPs)
	}
	if api.sshKeyOptions.PublicKey != run.SSHKey || api.sshKeyOptions.Name != "cloudburst-"+run.ID {
		t.Fatalf("registered SSH key = %#v", api.sshKeyOptions)
	}
}

func TestCreateDeletesFirewallWhenServerCreationFails(t *testing.T) {
	api := &fakeAPI{createServer: &hcloud.Server{ID: 44}, createServerErr: errors.New("server create failed")}
	run := newRun(t)
	if _, err := newAdapter(api).Create(context.Background(), run); !errors.Is(err, api.createServerErr) {
		t.Fatalf("Create() error = %v, want server create error", err)
	}
	if api.deletedFirewallID != 43 || api.deletedServerID != 44 {
		t.Fatalf("cleanup deleted server=%d firewall=%d", api.deletedServerID, api.deletedFirewallID)
	}
}

func TestNewFromEnvRequiresToken(t *testing.T) {
	t.Setenv("HCLOUD_TOKEN", "")
	if _, err := NewFromEnv(); err == nil {
		t.Fatal("NewFromEnv() succeeded without HCLOUD_TOKEN")
	}
}

func TestDeleteRemovesServerAndOwnedFirewall(t *testing.T) {
	run := newRun(t)
	api := &fakeAPI{
		firewall: &hcloud.Firewall{ID: 43, Name: "cloudburst-" + run.ID, Labels: run.Tags()},
		server:   &hcloud.Server{ID: 44, Labels: run.Tags()},
	}
	vm := provision.VM{ID: "44", RunID: run.ID}
	if err := newAdapter(api).Delete(context.Background(), vm); err != nil {
		t.Fatal(err)
	}
	if api.deletedServerID != 44 || api.deletedFirewallID != 43 {
		t.Fatalf("deleted server=%d firewall=%d", api.deletedServerID, api.deletedFirewallID)
	}
}

func TestDeleteRefusesUnownedServer(t *testing.T) {
	run := newRun(t)
	api := &fakeAPI{server: &hcloud.Server{ID: 44, Labels: map[string]string{"cloudburst-run-id": "another-run"}}}
	err := newAdapter(api).Delete(context.Background(), provision.VM{ID: "44", RunID: run.ID})
	if err == nil {
		t.Fatal("Delete() accepted a server with different ownership tags")
	}
	if api.deletedServerID != 0 {
		t.Fatalf("Delete() removed server %d", api.deletedServerID)
	}
}

func newRun(t *testing.T) provision.Run {
	t.Helper()
	run, err := provision.NewRun(provision.Hetzner, provision.HetznerCPX62, "")
	if err != nil {
		t.Fatal(err)
	}
	run.SSHKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExlZ2l0aW1hdGVLZXlNYXRlcmlhbA== test-key"
	return run
}

type fakeAPI struct {
	serverOptions     hcloud.ServerCreateOpts
	firewallOptions   hcloud.FirewallCreateOpts
	sshKeyOptions     hcloud.SSHKeyCreateOpts
	serverTypeName    string
	locationName      string
	imageName         string
	imageArchitecture hcloud.Architecture
	createServerErr   error
	createServer      *hcloud.Server
	deletedServerID   int64
	deletedFirewallID int64
	firewall          *hcloud.Firewall
	server            *hcloud.Server
}

func (f *fakeAPI) GetServerType(_ context.Context, name string) (*hcloud.ServerType, error) {
	f.serverTypeName = name
	return &hcloud.ServerType{Name: "CPX62", Architecture: hcloud.ArchitectureX86}, nil
}

func (f *fakeAPI) GetLocation(_ context.Context, name string) (*hcloud.Location, error) {
	f.locationName = name
	return &hcloud.Location{Name: name}, nil
}

func (f *fakeAPI) GetImage(_ context.Context, name string, architecture hcloud.Architecture) (*hcloud.Image, error) {
	f.imageName = name
	f.imageArchitecture = architecture
	return &hcloud.Image{Name: name, Type: hcloud.ImageTypeSystem, Status: hcloud.ImageStatusAvailable, OSFlavor: "ubuntu", OSVersion: "26.04", Architecture: architecture}, nil
}

func (f *fakeAPI) ListSSHKeys(context.Context) ([]*hcloud.SSHKey, error) {
	return nil, nil
}

func (f *fakeAPI) CreateSSHKey(_ context.Context, options hcloud.SSHKeyCreateOpts) (*hcloud.SSHKey, error) {
	f.sshKeyOptions = options
	return &hcloud.SSHKey{ID: 42, Name: options.Name, PublicKey: options.PublicKey}, nil
}

func (f *fakeAPI) CreateFirewall(_ context.Context, options hcloud.FirewallCreateOpts) (*hcloud.Firewall, error) {
	f.firewallOptions = options
	f.firewall = &hcloud.Firewall{ID: 43, Name: options.Name, Labels: options.Labels}
	return f.firewall, nil
}

func (f *fakeAPI) GetFirewall(context.Context, string) (*hcloud.Firewall, error) {
	return f.firewall, nil
}

func (f *fakeAPI) DeleteFirewall(_ context.Context, id int64) error {
	f.deletedFirewallID = id
	return nil
}

func (f *fakeAPI) CreateServer(_ context.Context, options hcloud.ServerCreateOpts) (*hcloud.Server, error) {
	f.serverOptions = options
	if f.createServerErr != nil {
		return f.createServer, f.createServerErr
	}
	f.server = &hcloud.Server{ID: 44, Labels: options.Labels, PublicNet: hcloud.ServerPublicNet{IPv4: hcloud.ServerPublicNetIPv4{IP: net.ParseIP("203.0.113.4")}}}
	return f.server, nil
}

func (f *fakeAPI) GetServer(context.Context, int64) (*hcloud.Server, error) {
	return f.server, nil
}

func (f *fakeAPI) DeleteServer(_ context.Context, id int64) error {
	f.deletedServerID = id
	return nil
}
