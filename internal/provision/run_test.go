package provision

import "testing"

func TestNewRunProfiles(t *testing.T) {
	tests := []struct {
		name     string
		provider Provider
		profile  Profile
		size     string
		market   Market
		location string
	}{
		{name: "AWS Spot", provider: AWS, profile: AWSSpot, size: "m9g.4xlarge", market: Spot, location: "eu-central-1"},
		{name: "AWS On-Demand", provider: AWS, profile: AWSOnDemand, size: "m9g.4xlarge", market: OnDemand, location: "eu-central-1"},
		{name: "Hetzner", provider: Hetzner, profile: HetznerCPX62, size: "CPX62", location: "fsn1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run, err := NewRun(tt.provider, tt.profile, "")
			if err != nil {
				t.Fatal(err)
			}
			if run.Provider != tt.provider || run.Profile != tt.profile || run.Size != tt.size || run.Market != tt.market || run.Location != tt.location {
				t.Fatalf("NewRun() = %#v", run)
			}
			if run.ID == "" {
				t.Fatal("NewRun() returned an empty ID")
			}
			if got, want := run.Tags(), map[string]string{"cloudburst-run-id": run.ID, "cloudburst-managed": "true"}; !equalTags(got, want) {
				t.Fatalf("Tags() = %v, want %v", got, want)
			}
		})
	}
}

func TestNewRunIDsAreUnique(t *testing.T) {
	first, err := NewRun(AWS, AWSSpot, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewRun(AWS, AWSSpot, "")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID {
		t.Fatalf("generated duplicate run ID %q", first.ID)
	}
}

func TestNewRunLocationOverride(t *testing.T) {
	run, err := NewRun(AWS, AWSSpot, "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	if run.Location != "us-east-1" {
		t.Fatalf("Location = %q, want us-east-1", run.Location)
	}
}

func TestNewRunRejectsUnsupportedCombination(t *testing.T) {
	if _, err := NewRun(AWS, HetznerCPX62, ""); err == nil {
		t.Fatal("NewRun() accepted an unsupported provider/profile combination")
	}
}

func equalTags(got, want map[string]string) bool {
	if len(got) != len(want) {
		return false
	}
	for key, value := range want {
		if got[key] != value {
			return false
		}
	}
	return true
}
