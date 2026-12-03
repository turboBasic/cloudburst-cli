package aws

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/turboBasic/cloudburst-cli/internal/provision"
)

const ubuntuAMIParameter = "/aws/service/canonical/ubuntu/server/26.04/stable/current/arm64/hvm/ebs-gp3/ami-id"

type ec2API interface {
	DescribeVpcs(context.Context, *ec2.DescribeVpcsInput) (*ec2.DescribeVpcsOutput, error)
	DescribeSubnets(context.Context, *ec2.DescribeSubnetsInput) (*ec2.DescribeSubnetsOutput, error)
	ImportKeyPair(context.Context, *ec2.ImportKeyPairInput) (*ec2.ImportKeyPairOutput, error)
	RunInstances(context.Context, *ec2.RunInstancesInput) (*ec2.RunInstancesOutput, error)
	DescribeInstances(context.Context, *ec2.DescribeInstancesInput) (*ec2.DescribeInstancesOutput, error)
	WaitInstanceRunning(context.Context, string) error
	TerminateInstances(context.Context, *ec2.TerminateInstancesInput) (*ec2.TerminateInstancesOutput, error)
	WaitInstanceTerminated(context.Context, string) error
	DescribeSecurityGroups(context.Context, *ec2.DescribeSecurityGroupsInput) (*ec2.DescribeSecurityGroupsOutput, error)
	DescribeKeyPairs(context.Context, *ec2.DescribeKeyPairsInput) (*ec2.DescribeKeyPairsOutput, error)
	DeleteKeyPair(context.Context, *ec2.DeleteKeyPairInput) (*ec2.DeleteKeyPairOutput, error)
}

type ssmAPI interface {
	GetParameter(context.Context, *ssm.GetParameterInput) (*ssm.GetParameterOutput, error)
}

type clients struct {
	ec2 ec2API
	ssm ssmAPI
}

type factory interface {
	Load(context.Context, string) (clients, error)
}

// Adapter provisions and deletes AWS EC2 instances.
type Adapter struct {
	factory factory
}

// New creates an AWS adapter that uses the AWS SDK default credential chain.
func New(logger *slog.Logger) *Adapter {
	return &Adapter{factory: sdkFactory{logger: logger}}
}

func newAdapter(factory factory) *Adapter {
	return &Adapter{factory: factory}
}

// Create launches the selected AWS profile in the selected region.
func (a *Adapter) Create(ctx context.Context, run provision.Run) (provision.VM, error) {
	var size string
	var market provision.Market
	switch run.Profile {
	case provision.AWSSpot:
		size, market = "m9g.4xlarge", provision.Spot
	case provision.AWSSpotSmall:
		size, market = "t4g.small", provision.Spot
	case provision.AWSOnDemand:
		size, market = "m9g.4xlarge", provision.OnDemand
	default:
		return provision.VM{}, fmt.Errorf("unsupported AWS run profile %q", run.Profile)
	}
	if run.Provider != provision.AWS || run.Size != size {
		return provision.VM{}, fmt.Errorf("unsupported AWS run profile %q", run.Profile)
	}
	if run.Market != market {
		return provision.VM{}, fmt.Errorf("market option does not match AWS profile %q", run.Profile)
	}
	if run.SSHKey == "" {
		return provision.VM{}, errors.New("run is missing a public SSH key")
	}
	clients, err := a.factory.Load(ctx, run.Location)
	if err != nil {
		return provision.VM{}, fmt.Errorf("load AWS clients for region %q: %w", run.Location, err)
	}
	parameter, err := clients.ssm.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(ubuntuAMIParameter)})
	if err != nil {
		return provision.VM{}, fmt.Errorf("resolve Ubuntu 26.04 ARM64 AMI: %w", err)
	}
	if parameter == nil || parameter.Parameter == nil || parameter.Parameter.Value == nil || !strings.HasPrefix(*parameter.Parameter.Value, "ami-") {
		return provision.VM{}, errors.New("AWS returned an invalid Ubuntu AMI ID")
	}
	subnetID, securityGroupID, err := cloudburstNetwork(ctx, clients.ec2)
	if err != nil {
		return provision.VM{}, err
	}
	keyName := resourceName(run.ID, "key")
	_, err = clients.ec2.ImportKeyPair(ctx, &ec2.ImportKeyPairInput{
		KeyName:           aws.String(keyName),
		PublicKeyMaterial: []byte(run.SSHKey),
		TagSpecifications: []types.TagSpecification{tagSpec(types.ResourceTypeKeyPair, run.Tags())},
	})
	if err != nil {
		return provision.VM{}, fmt.Errorf("import caller's AWS public SSH key: %w", err)
	}
	launch, err := clients.ec2.RunInstances(ctx, launchOptions(run, *parameter.Parameter.Value, subnetID, securityGroupID, keyName))
	if err != nil {
		return provision.VM{}, errors.Join(fmt.Errorf("launch AWS instance: %w", err), cleanupCreated(ctx, clients.ec2, "", keyName))
	}
	if launch == nil || len(launch.Instances) != 1 || launch.Instances[0].InstanceId == nil {
		return provision.VM{}, errors.Join(errors.New("AWS did not return the launched instance ID"), cleanupCreated(ctx, clients.ec2, "", keyName))
	}
	instanceID := *launch.Instances[0].InstanceId
	if err := clients.ec2.WaitInstanceRunning(ctx, instanceID); err != nil {
		return provision.VM{}, errors.Join(fmt.Errorf("wait for AWS instance %s to run: %w", instanceID, err), cleanupCreated(ctx, clients.ec2, instanceID, keyName))
	}
	instance, err := getInstance(ctx, clients.ec2, instanceID)
	if err != nil {
		return provision.VM{}, errors.Join(fmt.Errorf("get AWS instance %s: %w", instanceID, err), cleanupCreated(ctx, clients.ec2, instanceID, keyName))
	}
	if instance.PublicIpAddress == nil || net.ParseIP(*instance.PublicIpAddress) == nil {
		return provision.VM{}, errors.Join(errors.New("AWS instance has no public IPv4 address"), cleanupCreated(ctx, clients.ec2, instanceID, keyName))
	}
	return provision.VM{ID: instanceID, RunID: run.ID, Location: run.Location, Address: *instance.PublicIpAddress, SSHUser: "ubuntu"}, nil
}

// Delete terminates an AWS instance and deletes its run-owned key pair.
func (a *Adapter) Delete(ctx context.Context, vm provision.VM) error {
	if vm.RunID == "" || vm.Location == "" || vm.ID == "" {
		return errors.New("AWS VM is missing its run ID, region, or instance ID")
	}
	clients, err := a.factory.Load(ctx, vm.Location)
	if err != nil {
		return fmt.Errorf("load AWS clients for region %q: %w", vm.Location, err)
	}
	instance, err := getInstance(ctx, clients.ec2, vm.ID)
	if err != nil {
		return fmt.Errorf("get AWS instance %s: %w", vm.ID, err)
	}
	if tagValue(instance.Tags, "cloudburst-run-id") != vm.RunID {
		return fmt.Errorf("refusing to delete AWS instance %s without matching run ownership", vm.ID)
	}
	if instance.State == nil || instance.State.Name != types.InstanceStateNameTerminated {
		if _, err := clients.ec2.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{vm.ID}}); err != nil {
			return fmt.Errorf("terminate AWS instance %s: %w", vm.ID, err)
		}
		if err := clients.ec2.WaitInstanceTerminated(ctx, vm.ID); err != nil {
			return fmt.Errorf("wait for AWS instance %s to terminate: %w", vm.ID, err)
		}
	}
	return deleteOwnedKeyPair(ctx, clients.ec2, vm.RunID)
}

func cloudburstNetwork(ctx context.Context, client ec2API) (string, string, error) {
	vpcs, err := client.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{Filters: []types.Filter{{Name: aws.String("tag:cloudburst-managed"), Values: []string{"true"}}}})
	if err != nil {
		return "", "", fmt.Errorf("find Terraform-managed Cloudburst VPC: %w", err)
	}
	if vpcs == nil || len(vpcs.Vpcs) != 1 || vpcs.Vpcs[0].VpcId == nil {
		return "", "", errors.New("expected one Terraform-managed Cloudburst VPC; apply infra/aws first")
	}
	vpcID := *vpcs.Vpcs[0].VpcId
	subnets, err := client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{Filters: []types.Filter{
		{Name: aws.String("vpc-id"), Values: []string{vpcID}},
		{Name: aws.String("tag:cloudburst-managed"), Values: []string{"true"}},
		{Name: aws.String("state"), Values: []string{"available"}},
	}})
	if err != nil {
		return "", "", fmt.Errorf("find Cloudburst public subnets: %w", err)
	}
	if subnets == nil || len(subnets.Subnets) == 0 {
		return "", "", errors.New("cloudburst VPC has no available public subnet; apply infra/aws first")
	}
	sort.Slice(subnets.Subnets, func(i, j int) bool {
		return aws.ToString(subnets.Subnets[i].AvailabilityZone) < aws.ToString(subnets.Subnets[j].AvailabilityZone)
	})
	for _, subnet := range subnets.Subnets {
		if subnet.SubnetId != nil && subnet.VpcId != nil && *subnet.VpcId == vpcID && subnet.MapPublicIpOnLaunch != nil && *subnet.MapPublicIpOnLaunch {
			groups, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{Filters: []types.Filter{
				{Name: aws.String("vpc-id"), Values: []string{vpcID}},
				{Name: aws.String("group-name"), Values: []string{"cloudburst-vm"}},
			}})
			if err != nil {
				return "", "", fmt.Errorf("find Cloudburst VM security group: %w", err)
			}
			if groups == nil || len(groups.SecurityGroups) != 1 || groups.SecurityGroups[0].GroupId == nil {
				return "", "", errors.New("expected one Terraform-managed Cloudburst security group; apply infra/aws first")
			}
			return *subnet.SubnetId, *groups.SecurityGroups[0].GroupId, nil
		}
	}
	return "", "", errors.New("cloudburst VPC has no public subnet with public IPv4 assignment enabled")
}

func launchOptions(run provision.Run, imageID, subnetID, securityGroupID, keyName string) *ec2.RunInstancesInput {
	options := &ec2.RunInstancesInput{
		ImageId:      aws.String(imageID),
		InstanceType: types.InstanceType(run.Size),
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
		KeyName:      aws.String(keyName),
		NetworkInterfaces: []types.InstanceNetworkInterfaceSpecification{{
			AssociatePublicIpAddress: aws.Bool(true),
			DeviceIndex:              aws.Int32(0),
			SubnetId:                 aws.String(subnetID),
			Groups:                   []string{securityGroupID},
		}},
		TagSpecifications: []types.TagSpecification{
			tagSpec(types.ResourceTypeInstance, run.Tags()),
			tagSpec(types.ResourceTypeVolume, run.Tags()),
		},
	}
	if run.Market == provision.Spot {
		options.InstanceMarketOptions = &types.InstanceMarketOptionsRequest{
			MarketType: types.MarketTypeSpot,
			SpotOptions: &types.SpotMarketOptions{
				SpotInstanceType:             types.SpotInstanceTypeOneTime,
				InstanceInterruptionBehavior: types.InstanceInterruptionBehaviorTerminate,
			},
		}
	}
	return options
}

func tagSpec(resourceType types.ResourceType, values map[string]string) types.TagSpecification {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	tags := make([]types.Tag, 0, len(keys))
	for _, key := range keys {
		tags = append(tags, types.Tag{Key: aws.String(key), Value: aws.String(values[key])})
	}
	return types.TagSpecification{ResourceType: resourceType, Tags: tags}
}

func resourceName(runID, purpose string) string {
	return "cloudburst-" + purpose + "-" + runID
}

func getInstance(ctx context.Context, client ec2API, id string) (*types.Instance, error) {
	result, err := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{id}})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("AWS returned an empty instance result")
	}
	for _, reservation := range result.Reservations {
		for i := range reservation.Instances {
			if reservation.Instances[i].InstanceId != nil && *reservation.Instances[i].InstanceId == id {
				return &reservation.Instances[i], nil
			}
		}
	}
	return nil, fmt.Errorf("instance %s was not found", id)
}

func cleanupCreated(ctx context.Context, client ec2API, instanceID, keyName string) error {
	if instanceID != "" {
		if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}}); err != nil {
			return errors.Join(fmt.Errorf("terminate partially created AWS instance: %w", err), deleteKeyPair(ctx, client, keyName))
		}
		if err := client.WaitInstanceTerminated(ctx, instanceID); err != nil {
			return errors.Join(fmt.Errorf("wait for partially created AWS instance to terminate: %w", err), deleteKeyPair(ctx, client, keyName))
		}
	}
	return deleteKeyPair(ctx, client, keyName)
}

func deleteKeyPair(ctx context.Context, client ec2API, name string) error {
	if name == "" {
		return nil
	}
	_, err := client.DeleteKeyPair(ctx, &ec2.DeleteKeyPairInput{KeyName: aws.String(name)})
	if err != nil {
		return fmt.Errorf("delete AWS key pair %q: %w", name, err)
	}
	return nil
}

func deleteOwnedKeyPair(ctx context.Context, client ec2API, runID string) error {
	if runID == "" {
		return nil
	}
	name := resourceName(runID, "key")
	result, err := client.DescribeKeyPairs(ctx, &ec2.DescribeKeyPairsInput{KeyNames: []string{name}})
	if err != nil {
		return fmt.Errorf("find AWS key pair %q: %w", name, err)
	}
	if result == nil {
		return errors.New("AWS returned an empty key pair result")
	}
	if len(result.KeyPairs) == 0 {
		return nil
	}
	if tagValue(result.KeyPairs[0].Tags, "cloudburst-run-id") != runID {
		return fmt.Errorf("refusing to delete unowned AWS key pair %q", name)
	}
	return deleteKeyPair(ctx, client, name)
}

func tagValue(tags []types.Tag, key string) string {
	for _, tag := range tags {
		if tag.Key != nil && *tag.Key == key && tag.Value != nil {
			return *tag.Value
		}
	}
	return ""
}
