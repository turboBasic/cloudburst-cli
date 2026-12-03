package provision

import (
	"context"
	"crypto/rand"
	"fmt"
)

type Provider string

const (
	AWS     Provider = "aws"
	Hetzner Provider = "hetzner"
)

type Profile string

const (
	AWSSpot      Profile = "aws-spot"
	AWSSpotSmall Profile = "aws-spot-small"
	AWSOnDemand  Profile = "aws-on-demand"
	HetznerCPX62 Profile = "hetzner-cpx62"
)

type Market string

const (
	Spot     Market = "spot"
	OnDemand Market = "on-demand"
)

type Run struct {
	ID       string
	Provider Provider
	Profile  Profile
	Size     string
	Market   Market
	Location string
	SSHKey   string
}

func NewRun(provider Provider, profile Profile, location string) (Run, error) {
	profiles := map[Profile]struct {
		provider Provider
		size     string
		market   Market
		location string
	}{
		AWSSpot:      {AWS, "m9g.4xlarge", Spot, "eu-central-1"},
		AWSSpotSmall: {AWS, "t4g.small", Spot, "eu-central-1"},
		AWSOnDemand:  {AWS, "m9g.4xlarge", OnDemand, "eu-central-1"},
		HetznerCPX62: {Hetzner, "CPX62", "", "fsn1"},
	}
	selected, ok := profiles[profile]
	if !ok || selected.provider != provider {
		return Run{}, fmt.Errorf("unsupported provider/profile combination %q/%q", provider, profile)
	}
	if location == "" {
		location = selected.location
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return Run{}, fmt.Errorf("generate run ID: %w", err)
	}
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return Run{
		ID:       fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16]),
		Provider: provider,
		Profile:  profile,
		Size:     selected.size,
		Market:   selected.market,
		Location: location,
	}, nil
}

func (r Run) Tags() map[string]string {
	return map[string]string{"cloudburst-run-id": r.ID, "cloudburst-managed": "true"}
}

type VM struct {
	ID       string
	RunID    string
	Location string
	Address  string
	SSHUser  string
}

type ProviderClient interface {
	Create(context.Context, Run) (VM, error)
	Delete(context.Context, VM) error
}

type SSHReadinessChecker interface {
	WaitSSH(context.Context, VM, string) error
}
