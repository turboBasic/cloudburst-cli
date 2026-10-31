package hetzner

import (
	"context"
	"errors"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
	"github.com/hetznercloud/hcloud-go/v2/hcloud/exp/actionutil"
)

type sdkAPI struct {
	client *hcloud.Client
}

func (s sdkAPI) GetServerType(ctx context.Context, name string) (*hcloud.ServerType, error) {
	resource, _, err := s.client.ServerType.GetByName(ctx, name)
	return resource, err
}

func (s sdkAPI) GetLocation(ctx context.Context, name string) (*hcloud.Location, error) {
	resource, _, err := s.client.Location.GetByName(ctx, name)
	return resource, err
}

func (s sdkAPI) GetImage(ctx context.Context, name string, architecture hcloud.Architecture) (*hcloud.Image, error) {
	resource, _, err := s.client.Image.GetByNameAndArchitecture(ctx, name, architecture)
	return resource, err
}

func (s sdkAPI) ListSSHKeys(ctx context.Context) ([]*hcloud.SSHKey, error) {
	return s.client.SSHKey.All(ctx)
}

func (s sdkAPI) CreateSSHKey(ctx context.Context, options hcloud.SSHKeyCreateOpts) (*hcloud.SSHKey, error) {
	resource, _, err := s.client.SSHKey.Create(ctx, options)
	return resource, err
}

func (s sdkAPI) CreateFirewall(ctx context.Context, options hcloud.FirewallCreateOpts) (*hcloud.Firewall, error) {
	result, _, err := s.client.Firewall.Create(ctx, options)
	if err != nil {
		return nil, err
	}
	if err := s.client.Action.WaitFor(ctx, result.Actions...); err != nil {
		return result.Firewall, err
	}
	return result.Firewall, nil
}

func (s sdkAPI) GetFirewall(ctx context.Context, name string) (*hcloud.Firewall, error) {
	firewall, _, err := s.client.Firewall.GetByName(ctx, name)
	return firewall, err
}

func (s sdkAPI) DeleteFirewall(ctx context.Context, id int64) error {
	_, err := s.client.Firewall.Delete(ctx, &hcloud.Firewall{ID: id})
	return err
}

func (s sdkAPI) CreateServer(ctx context.Context, options hcloud.ServerCreateOpts) (*hcloud.Server, error) {
	result, _, err := s.client.Server.Create(ctx, options)
	if err != nil {
		return result.Server, err
	}
	if err := s.client.Action.WaitFor(ctx, actionutil.AppendNext(result.Action, result.NextActions)...); err != nil {
		return result.Server, err
	}
	if result.Server == nil {
		return nil, errors.New("server create returned no server")
	}
	server, _, err := s.client.Server.GetByID(ctx, result.Server.ID)
	return server, err
}

func (s sdkAPI) GetServer(ctx context.Context, id int64) (*hcloud.Server, error) {
	server, _, err := s.client.Server.GetByID(ctx, id)
	return server, err
}

func (s sdkAPI) DeleteServer(ctx context.Context, id int64) error {
	result, _, err := s.client.Server.DeleteWithResult(ctx, &hcloud.Server{ID: id})
	if err != nil {
		return err
	}
	return s.client.Action.WaitFor(ctx, result.Action)
}
