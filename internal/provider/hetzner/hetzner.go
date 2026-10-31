package hetzner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

const ubuntuImage = "ubuntu-26.04"

type api interface {
	GetServerType(context.Context, string) (*hcloud.ServerType, error)
	GetLocation(context.Context, string) (*hcloud.Location, error)
	GetImage(context.Context, string, hcloud.Architecture) (*hcloud.Image, error)
	ListSSHKeys(context.Context) ([]*hcloud.SSHKey, error)
	CreateSSHKey(context.Context, hcloud.SSHKeyCreateOpts) (*hcloud.SSHKey, error)
	CreateFirewall(context.Context, hcloud.FirewallCreateOpts) (*hcloud.Firewall, error)
	GetFirewall(context.Context, string) (*hcloud.Firewall, error)
	DeleteFirewall(context.Context, int64) error
	CreateServer(context.Context, hcloud.ServerCreateOpts) (*hcloud.Server, error)
	GetServer(context.Context, int64) (*hcloud.Server, error)
	DeleteServer(context.Context, int64) error
}

// Adapter provisions and deletes Hetzner Cloud servers.
type Adapter struct {
	api api
}

// NewFromEnv builds a Hetzner adapter from the HCLOUD_TOKEN environment variable.
func NewFromEnv() (*Adapter, error) {
	token := os.Getenv("HCLOUD_TOKEN")
	if token == "" {
		return nil, errors.New("HCLOUD_TOKEN is required for Hetzner")
	}
	return &Adapter{api: sdkAPI{client: hcloud.NewClient(hcloud.WithToken(token))}}, nil
}

func newAdapter(api api) *Adapter {
	return &Adapter{api: api}
}

// Create provisions a CPX62 server with the selected Ubuntu image, key, and SSH firewall.
func (a *Adapter) Create(ctx context.Context, run provision.Run) (provision.VM, error) {
	if run.Provider != provision.Hetzner || run.Profile != provision.HetznerCPX62 || run.Size != "CPX62" {
		return provision.VM{}, fmt.Errorf("unsupported Hetzner run profile %q", run.Profile)
	}
	serverType, err := a.api.GetServerType(ctx, run.Size)
	if err != nil {
		return provision.VM{}, fmt.Errorf("resolve Hetzner server type: %w", err)
	}
	if serverType == nil || serverType.Name != run.Size || serverType.Architecture == "" {
		return provision.VM{}, errors.New("server type from Hetzner has no architecture")
	}
	location, err := a.api.GetLocation(ctx, run.Location)
	if err != nil {
		return provision.VM{}, fmt.Errorf("resolve Hetzner location: %w", err)
	}
	if location == nil || location.Name != run.Location {
		return provision.VM{}, fmt.Errorf("location %q was not found", run.Location)
	}
	image, err := a.api.GetImage(ctx, ubuntuImage, serverType.Architecture)
	if err != nil {
		return provision.VM{}, fmt.Errorf("resolve Ubuntu image for %s: %w", serverType.Architecture, err)
	}
	if image == nil || image.Name != ubuntuImage || image.Type != hcloud.ImageTypeSystem || image.Status != hcloud.ImageStatusAvailable || image.OSFlavor != "ubuntu" || image.OSVersion != "26.04" || image.Architecture != serverType.Architecture {
		return provision.VM{}, fmt.Errorf("available Ubuntu 26.04 image for %s was not found", serverType.Architecture)
	}
	key, err := a.sshKey(ctx, run)
	if err != nil {
		return provision.VM{}, err
	}
	if key == nil || key.ID == 0 {
		return provision.VM{}, errors.New("provider returned an invalid SSH key")
	}
	firewallName := "cloudburst-" + run.ID
	firewall, err := a.api.CreateFirewall(ctx, firewallOptions(firewallName, run.Tags()))
	if err != nil {
		return provision.VM{}, errors.Join(fmt.Errorf("create Hetzner SSH firewall: %w", err), cleanupCreated(ctx, a.api, nil, firewall))
	}
	if firewall == nil || firewall.ID == 0 {
		return provision.VM{}, errors.New("provider returned an invalid SSH firewall")
	}
	server, err := a.api.CreateServer(ctx, hcloud.ServerCreateOpts{
		Name:       firewallName,
		ServerType: serverType,
		Image:      image,
		SSHKeys:    []*hcloud.SSHKey{key},
		Location:   location,
		Labels:     run.Tags(),
		Firewalls:  []*hcloud.ServerCreateFirewall{{Firewall: *firewall}},
		PublicNet:  &hcloud.ServerCreatePublicNet{EnableIPv4: true, EnableIPv6: false},
	})
	if err != nil {
		return provision.VM{}, errors.Join(fmt.Errorf("create Hetzner server: %w", err), cleanupCreated(ctx, a.api, server, firewall))
	}
	if server == nil || server.PublicNet.IPv4.IP == nil || server.PublicNet.IPv4.IP.IsUnspecified() {
		return provision.VM{}, errors.Join(errors.New("server has no public IPv4 address"), cleanupCreated(ctx, a.api, server, firewall))
	}
	return provision.VM{ID: strconv.FormatInt(server.ID, 10), RunID: run.ID, Location: run.Location, Address: server.PublicNet.IPv4.IP.String(), SSHUser: "root"}, nil
}

// Delete removes the server and its run-owned firewall.
func (a *Adapter) Delete(ctx context.Context, vm provision.VM) error {
	if vm.RunID == "" {
		return errors.New("VM is missing its run ID")
	}
	serverID, err := strconv.ParseInt(vm.ID, 10, 64)
	if err != nil {
		return fmt.Errorf("parse Hetzner server ID: %w", err)
	}
	if serverID <= 0 {
		return errors.New("server ID must be positive")
	}
	server, err := a.api.GetServer(ctx, serverID)
	if err != nil {
		return fmt.Errorf("get Hetzner server %s: %w", vm.ID, err)
	}
	if server == nil || server.Labels["cloudburst-run-id"] != vm.RunID {
		return fmt.Errorf("refusing to delete Hetzner server %s without matching run ownership", vm.ID)
	}
	if err := a.api.DeleteServer(ctx, serverID); err != nil {
		return fmt.Errorf("delete Hetzner server %s: %w", vm.ID, err)
	}
	firewall, err := a.api.GetFirewall(ctx, "cloudburst-"+vm.RunID)
	if err != nil {
		return fmt.Errorf("find Hetzner firewall for run %s: %w", vm.RunID, err)
	}
	if firewall == nil {
		return nil
	}
	if firewall.Labels["cloudburst-run-id"] != vm.RunID {
		return fmt.Errorf("refusing to delete unowned Hetzner firewall %q", firewall.Name)
	}
	if err := a.api.DeleteFirewall(ctx, firewall.ID); err != nil {
		return fmt.Errorf("delete Hetzner firewall %q: %w", firewall.Name, err)
	}
	return nil
}

func (a *Adapter) sshKey(ctx context.Context, run provision.Run) (*hcloud.SSHKey, error) {
	if run.SSHKey == "" {
		return nil, errors.New("run is missing a public SSH key")
	}
	keys, err := a.api.ListSSHKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("list Hetzner SSH keys: %w", err)
	}
	for _, key := range keys {
		if key.PublicKey == run.SSHKey {
			return key, nil
		}
	}
	key, err := a.api.CreateSSHKey(ctx, hcloud.SSHKeyCreateOpts{
		Name:      "cloudburst-" + run.ID,
		PublicKey: run.SSHKey,
		Labels:    run.Tags(),
	})
	if err != nil {
		return nil, fmt.Errorf("register Hetzner public SSH key: %w", err)
	}
	return key, nil
}

func firewallOptions(name string, labels map[string]string) hcloud.FirewallCreateOpts {
	port := "22"
	return hcloud.FirewallCreateOpts{
		Name:   name,
		Labels: labels,
		Rules: []hcloud.FirewallRule{{
			Direction: hcloud.FirewallRuleDirectionIn,
			Protocol:  hcloud.FirewallRuleProtocolTCP,
			Port:      &port,
			SourceIPs: []net.IPNet{
				{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)},
				{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)},
			},
		}},
	}
}

func cleanupCreated(ctx context.Context, api api, server *hcloud.Server, firewall *hcloud.Firewall) error {
	var cleanupErr error
	if server != nil {
		if err := api.DeleteServer(ctx, server.ID); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("delete partially created Hetzner server: %w", err))
		}
	}
	if firewall != nil {
		if err := api.DeleteFirewall(ctx, firewall.ID); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("delete partially created Hetzner firewall: %w", err))
		}
	}
	return cleanupErr
}
