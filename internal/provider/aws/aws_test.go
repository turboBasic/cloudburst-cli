package aws

import (
	"context"
	"errors"
	"net"
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmTypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

func TestCreateUsesUbuntuARM64AndSelectedAWSProfile(t *testing.T) {
	tests := []struct {
		name    string
		profile provision.Profile
		market  provision.Market
		spot    bool
	}{
		{name: "Spot", profile: provision.AWSSpot, market: provision.Spot, spot: true},
		{name: "On-Demand", profile: provision.AWSOnDemand, market: provision.OnDemand},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := newRun(t, tt.profile)
			api := &fakeEC2{runID: run.ID}
			ssm := &fakeSSM{}
			factory := &fakeFactory{clients: clients{ec2: api, ssm: ssm}}
			vm, err := newAdapter(factory).Create(context.Background(), run)
			if err != nil {
				t.Fatal(err)
			}
			if vm.ID != "i-cloudburst" || vm.RunID != run.ID || vm.Location != "eu-central-1" || vm.Address != "198.51.100.10" || vm.SSHUser != "ubuntu" {
				t.Fatalf("VM = %#v", vm)
			}
			if factory.region != "eu-central-1" || ssm.parameterName != ubuntuAMIParameter {
				t.Fatalf("region/AMI parameter = %q / %q", factory.region, ssm.parameterName)
			}
			if api.securityGroupInput.VpcId == nil || *api.securityGroupInput.VpcId != "vpc-default" || *api.securityGroupInput.GroupName != resourceName(run.ID, "ssh") {
				t.Fatalf("security group input = %#v", api.securityGroupInput)
			}
			if api.ingressInput.GroupId == nil || *api.ingressInput.GroupId != "sg-cloudburst" || len(api.ingressInput.IpPermissions) != 1 {
				t.Fatalf("SSH ingress input = %#v", api.ingressInput)
			}
			permission := api.ingressInput.IpPermissions[0]
			if *permission.IpProtocol != "tcp" || *permission.FromPort != 22 || *permission.ToPort != 22 || len(permission.IpRanges) != 1 || *permission.IpRanges[0].CidrIp != "0.0.0.0/0" {
				t.Fatalf("SSH permission = %#v", permission)
			}
			if api.keyInput.KeyName == nil || *api.keyInput.KeyName != resourceName(run.ID, "key") || string(api.keyInput.PublicKeyMaterial) != run.SSHKey {
				t.Fatalf("key input = %#v", api.keyInput)
			}
			launch := api.launchInput
			if *launch.ImageId != "ami-ubuntu-arm64" || launch.InstanceType != types.InstanceType("m9g.4xlarge") || *launch.MinCount != 1 || *launch.MaxCount != 1 || *launch.KeyName != resourceName(run.ID, "key") || launch.UserData != nil {
				t.Fatalf("launch image/type/count/key = %s / %s / %d,%d / %s", *launch.ImageId, launch.InstanceType, *launch.MinCount, *launch.MaxCount, *launch.KeyName)
			}
			if len(launch.NetworkInterfaces) != 1 || !*launch.NetworkInterfaces[0].AssociatePublicIpAddress || *launch.NetworkInterfaces[0].SubnetId != "subnet-a" || !reflect.DeepEqual(launch.NetworkInterfaces[0].Groups, []string{"sg-cloudburst"}) {
				t.Fatalf("network interface = %#v", launch.NetworkInterfaces)
			}
			if tt.spot {
				if launch.InstanceMarketOptions == nil || launch.InstanceMarketOptions.MarketType != types.MarketTypeSpot || launch.InstanceMarketOptions.SpotOptions == nil || launch.InstanceMarketOptions.SpotOptions.SpotInstanceType != types.SpotInstanceTypeOneTime || launch.InstanceMarketOptions.SpotOptions.InstanceInterruptionBehavior != types.InstanceInterruptionBehaviorTerminate {
					t.Fatalf("Spot market options = %#v", launch.InstanceMarketOptions)
				}
			} else if launch.InstanceMarketOptions != nil {
				t.Fatalf("On-Demand profile has market options %#v", launch.InstanceMarketOptions)
			}
			taggedResources := make(map[types.ResourceType]bool)
			for _, spec := range launch.TagSpecifications {
				if spec.ResourceType != types.ResourceTypeInstance && spec.ResourceType != types.ResourceTypeVolume {
					continue
				}
				taggedResources[spec.ResourceType] = true
				if !reflect.DeepEqual(tagMap(spec.Tags), run.Tags()) {
					t.Fatalf("%s tags = %v", spec.ResourceType, tagMap(spec.Tags))
				}
			}
			if !taggedResources[types.ResourceTypeInstance] || !taggedResources[types.ResourceTypeVolume] {
				t.Fatalf("instance and volume tags are incomplete: %v", taggedResources)
			}
			if !reflect.DeepEqual(tagMap(api.securityGroupInput.TagSpecifications[0].Tags), run.Tags()) || !reflect.DeepEqual(tagMap(api.keyInput.TagSpecifications[0].Tags), run.Tags()) {
				t.Fatal("security group or key pair is missing run ownership tags")
			}
			if !api.waitedRunning {
				t.Fatal("Create() did not wait for the instance to run")
			}
		})
	}
}

func TestCreateCleansResourcesWhenInstanceWaitFails(t *testing.T) {
	run := newRun(t, provision.AWSSpot)
	api := &fakeEC2{runID: run.ID, waitRunningErr: errors.New("wait failed")}
	clients := clients{ec2: api, ssm: &fakeSSM{}}
	if _, err := newAdapter(&fakeFactory{clients: clients}).Create(context.Background(), run); !errors.Is(err, api.waitRunningErr) {
		t.Fatalf("Create() error = %v, want wait error", err)
	}
	if api.terminatedID != "i-cloudburst" || !api.waitedTerminated || api.deletedSecurityGroup != "sg-cloudburst" || api.deletedKeyPair != resourceName(run.ID, "key") {
		t.Fatalf("cleanup: terminated=%q waited=%t group=%q key=%q", api.terminatedID, api.waitedTerminated, api.deletedSecurityGroup, api.deletedKeyPair)
	}
}

func TestDeleteRefusesUnownedInstance(t *testing.T) {
	run := newRun(t, provision.AWSSpot)
	api := &fakeEC2{instanceTags: []types.Tag{{Key: aws.String("cloudburst-run-id"), Value: aws.String("another-run")}}}
	err := newAdapter(&fakeFactory{clients: clients{ec2: api, ssm: &fakeSSM{}}}).Delete(context.Background(), provision.VM{ID: "i-cloudburst", RunID: run.ID, Location: run.Location})
	if err == nil {
		t.Fatal("Delete() accepted an instance with different run tags")
	}
	if api.terminatedID != "" {
		t.Fatalf("Delete() terminated instance %q", api.terminatedID)
	}
}

func newRun(t *testing.T, profile provision.Profile) provision.Run {
	t.Helper()
	run, err := provision.NewRun(provision.AWS, profile, "")
	if err != nil {
		t.Fatal(err)
	}
	run.SSHKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExlZ2l0aW1hdGVLZXlNYXRlcmlhbA== test-key"
	return run
}

func tagMap(tags []types.Tag) map[string]string {
	result := make(map[string]string, len(tags))
	for _, tag := range tags {
		result[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
	}
	return result
}

type fakeFactory struct {
	clients clients
	region  string
}

func (f *fakeFactory) Load(_ context.Context, region string) (clients, error) {
	f.region = region
	return f.clients, nil
}

type fakeSSM struct {
	parameterName string
}

func (f *fakeSSM) GetParameter(_ context.Context, input *ssm.GetParameterInput) (*ssm.GetParameterOutput, error) {
	f.parameterName = aws.ToString(input.Name)
	return &ssm.GetParameterOutput{Parameter: &ssmTypes.Parameter{Value: aws.String("ami-ubuntu-arm64")}}, nil
}

type fakeEC2 struct {
	securityGroupInput   *ec2.CreateSecurityGroupInput
	ingressInput         *ec2.AuthorizeSecurityGroupIngressInput
	keyInput             *ec2.ImportKeyPairInput
	launchInput          *ec2.RunInstancesInput
	waitRunningErr       error
	waitedRunning        bool
	terminatedID         string
	waitedTerminated     bool
	deletedSecurityGroup string
	deletedKeyPair       string
	instanceTags         []types.Tag
	runID                string
}

func (f *fakeEC2) DescribeVpcs(_ context.Context, input *ec2.DescribeVpcsInput) (*ec2.DescribeVpcsOutput, error) {
	if len(input.Filters) != 1 || aws.ToString(input.Filters[0].Name) != "is-default" || !reflect.DeepEqual(input.Filters[0].Values, []string{"true"}) {
		return nil, errors.New("default VPC filter missing")
	}
	return &ec2.DescribeVpcsOutput{Vpcs: []types.Vpc{{VpcId: aws.String("vpc-default")}}}, nil
}

func (f *fakeEC2) DescribeSubnets(_ context.Context, input *ec2.DescribeSubnetsInput) (*ec2.DescribeSubnetsOutput, error) {
	if len(input.Filters) != 3 {
		return nil, errors.New("default subnet filters missing")
	}
	return &ec2.DescribeSubnetsOutput{Subnets: []types.Subnet{
		{SubnetId: aws.String("subnet-z"), VpcId: aws.String("vpc-default"), AvailabilityZone: aws.String("eu-central-1b")},
		{SubnetId: aws.String("subnet-a"), VpcId: aws.String("vpc-default"), AvailabilityZone: aws.String("eu-central-1a")},
	}}, nil
}

func (f *fakeEC2) CreateSecurityGroup(_ context.Context, input *ec2.CreateSecurityGroupInput) (*ec2.CreateSecurityGroupOutput, error) {
	f.securityGroupInput = input
	return &ec2.CreateSecurityGroupOutput{GroupId: aws.String("sg-cloudburst")}, nil
}

func (f *fakeEC2) AuthorizeSecurityGroupIngress(_ context.Context, input *ec2.AuthorizeSecurityGroupIngressInput) (*ec2.AuthorizeSecurityGroupIngressOutput, error) {
	f.ingressInput = input
	return &ec2.AuthorizeSecurityGroupIngressOutput{}, nil
}

func (f *fakeEC2) ImportKeyPair(_ context.Context, input *ec2.ImportKeyPairInput) (*ec2.ImportKeyPairOutput, error) {
	f.keyInput = input
	return &ec2.ImportKeyPairOutput{KeyName: input.KeyName}, nil
}

func (f *fakeEC2) RunInstances(_ context.Context, input *ec2.RunInstancesInput) (*ec2.RunInstancesOutput, error) {
	f.launchInput = input
	return &ec2.RunInstancesOutput{Instances: []types.Instance{{InstanceId: aws.String("i-cloudburst")}}}, nil
}

func (f *fakeEC2) DescribeInstances(context.Context, *ec2.DescribeInstancesInput) (*ec2.DescribeInstancesOutput, error) {
	tags := f.instanceTags
	if tags == nil {
		tags = []types.Tag{{Key: aws.String("cloudburst-run-id"), Value: aws.String(f.runID)}}
	}
	return &ec2.DescribeInstancesOutput{Reservations: []types.Reservation{{Instances: []types.Instance{{
		InstanceId:      aws.String("i-cloudburst"),
		PublicIpAddress: aws.String(net.ParseIP("198.51.100.10").String()),
		State:           &types.InstanceState{Name: types.InstanceStateNameRunning},
		Tags:            tags,
	}}}}}, nil
}

func (f *fakeEC2) WaitInstanceRunning(context.Context, string) error {
	f.waitedRunning = true
	return f.waitRunningErr
}

func (f *fakeEC2) TerminateInstances(_ context.Context, input *ec2.TerminateInstancesInput) (*ec2.TerminateInstancesOutput, error) {
	f.terminatedID = input.InstanceIds[0]
	return &ec2.TerminateInstancesOutput{}, nil
}

func (f *fakeEC2) WaitInstanceTerminated(context.Context, string) error {
	f.waitedTerminated = true
	return nil
}

func (f *fakeEC2) DescribeSecurityGroups(context.Context, *ec2.DescribeSecurityGroupsInput) (*ec2.DescribeSecurityGroupsOutput, error) {
	return &ec2.DescribeSecurityGroupsOutput{SecurityGroups: []types.SecurityGroup{{GroupId: aws.String("sg-cloudburst"), Tags: []types.Tag{{Key: aws.String("cloudburst-run-id"), Value: aws.String(f.runID)}}}}}, nil
}

func (f *fakeEC2) DeleteSecurityGroup(_ context.Context, input *ec2.DeleteSecurityGroupInput) (*ec2.DeleteSecurityGroupOutput, error) {
	f.deletedSecurityGroup = aws.ToString(input.GroupId)
	return &ec2.DeleteSecurityGroupOutput{}, nil
}

func (f *fakeEC2) DescribeKeyPairs(context.Context, *ec2.DescribeKeyPairsInput) (*ec2.DescribeKeyPairsOutput, error) {
	return &ec2.DescribeKeyPairsOutput{KeyPairs: []types.KeyPairInfo{{Tags: []types.Tag{{Key: aws.String("cloudburst-run-id"), Value: aws.String(f.runID)}}}}}, nil
}

func (f *fakeEC2) DeleteKeyPair(_ context.Context, input *ec2.DeleteKeyPairInput) (*ec2.DeleteKeyPairOutput, error) {
	f.deletedKeyPair = aws.ToString(input.KeyName)
	return &ec2.DeleteKeyPairOutput{}, nil
}
