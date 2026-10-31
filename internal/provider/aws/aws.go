package aws

import (
	"context"
	"errors"
	"fmt"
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
	CreateSecurityGroup(context.Context, *ec2.CreateSecurityGroupInput) (*ec2.CreateSecurityGroupOutput, error)
	AuthorizeSecurityGroupIngress(context.Context, *ec2.AuthorizeSecurityGroupIngressInput) (*ec2.AuthorizeSecurityGroupIngressOutput, error)
	ImportKeyPair(context.Context, *ec2.ImportKeyPairInput) (*ec2.ImportKeyPairOutput, error)
	RunInstances(context.Context, *ec2.RunInstancesInput) (*ec2.RunInstancesOutput, error)
	DescribeInstances(context.Context, *ec2.DescribeInstancesInput) (*ec2.DescribeInstancesOutput, error)
	WaitInstanceRunning(context.Context, string) error
	TerminateInstances(context.Context, *ec2.TerminateInstancesInput) (*ec2.TerminateInstancesOutput, error)
	WaitInstanceTerminated(context.Context, string) error
	DescribeSecurityGroups(context.Context, *ec2.DescribeSecurityGroupsInput) (*ec2.DescribeSecurityGroupsOutput, error)
	DeleteSecurityGroup(context.Context, *ec2.DeleteSecurityGroupInput) (*ec2.DeleteSecurityGroupOutput, error)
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
func New() *Adapter {
	return &Adapter{factory: sdkFactory{}}
}

func newAdapter(factory factory) *Adapter {
	return &Adapter{factory: factory}
}

// Create launches the selected AWS profile in the selected region.
func (a *Adapter) Create(ctx context.Context, run provision.Run) (provision.VM, error) {
	if run.Provider != provision.AWS || run.Size != "m9g.4xlarge" || (run.Profile != provision.AWSSpot && run.Profile != provision.AWSOnDemand) {
		return provision.VM{}, fmt.Errorf("unsupported AWS run profile %q", run.Profile)
	}
	if run.Profile == provision.AWSSpot && run.Market != provision.Spot || run.Profile == provision.AWSOnDemand && run.Market != provision.OnDemand {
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
	vpcID, subnetID, err := defaultNetwork(ctx, clients.ec2)
	if err != nil {
		return provision.VM{}, err
	}
	securityGroupName := resourceName(run.ID, "ssh")
	keyName := resourceName(run.ID, "key")
	securityGroup, err := clients.ec2.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:         aws.String(securityGroupName),
		Description:       aws.String("Cloudburst SSH access for run " + run.ID),
		VpcId:             aws.String(vpcID),
		TagSpecifications: []types.TagSpecification{tagSpec(types.ResourceTypeSecurityGroup, run.Tags())},
	})
	if err != nil {
		return provision.VM{}, fmt.Errorf("create AWS SSH security group: %w", err)
	}
	if securityGroup == nil || securityGroup.GroupId == nil {
		return provision.VM{}, errors.Join(errors.New("AWS did not return a security group ID"), deleteSecurityGroup(ctx, clients.ec2, "", securityGroupName))
	}
	securityGroupID := *securityGroup.GroupId
	_, err = clients.ec2.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(securityGroupID),
		IpPermissions: []types.IpPermission{{
			IpProtocol: aws.String("tcp"),
			FromPort:   aws.Int32(22),
			ToPort:     aws.Int32(22),
			IpRanges:   []types.IpRange{{CidrIp: aws.String("0.0.0.0/0")}},
		}},
		TagSpecifications: []types.TagSpecification{tagSpec(types.ResourceTypeSecurityGroupRule, run.Tags())},
	})
	if err != nil {
		return provision.VM{}, errors.Join(fmt.Errorf("allow inbound SSH: %w", err), deleteSecurityGroup(ctx, clients.ec2, securityGroupID, securityGroupName))
	}
	_, err = clients.ec2.ImportKeyPair(ctx, &ec2.ImportKeyPairInput{
		KeyName:           aws.String(keyName),
		PublicKeyMaterial: []byte(run.SSHKey),
		TagSpecifications: []types.TagSpecification{tagSpec(types.ResourceTypeKeyPair, run.Tags())},
	})
	if err != nil {
		return provision.VM{}, errors.Join(fmt.Errorf("import caller's AWS public SSH key: %w", err), deleteSecurityGroup(ctx, clients.ec2, securityGroupID, securityGroupName))
	}
	launch, err := clients.ec2.RunInstances(ctx, launchOptions(run, *parameter.Parameter.Value, subnetID, securityGroupID, keyName))
	if err != nil {
		return provision.VM{}, errors.Join(fmt.Errorf("launch AWS instance: %w", err), cleanupCreated(ctx, clients.ec2, "", securityGroupID, securityGroupName, keyName))
	}
	if launch == nil || len(launch.Instances) != 1 || launch.Instances[0].InstanceId == nil {
		return provision.VM{}, errors.Join(errors.New("AWS did not return the launched instance ID"), cleanupCreated(ctx, clients.ec2, "", securityGroupID, securityGroupName, keyName))
	}
	instanceID := *launch.Instances[0].InstanceId
	if err := clients.ec2.WaitInstanceRunning(ctx, instanceID); err != nil {
		return provision.VM{}, errors.Join(fmt.Errorf("wait for AWS instance %s to run: %w", instanceID, err), cleanupCreated(ctx, clients.ec2, instanceID, securityGroupID, securityGroupName, keyName))
	}
	instance, err := getInstance(ctx, clients.ec2, instanceID)
	if err != nil {
		return provision.VM{}, errors.Join(fmt.Errorf("get AWS instance %s: %w", instanceID, err), cleanupCreated(ctx, clients.ec2, instanceID, securityGroupID, securityGroupName, keyName))
	}
	if instance.PublicIpAddress == nil || net.ParseIP(*instance.PublicIpAddress) == nil {
		return provision.VM{}, errors.Join(errors.New("AWS instance has no public IPv4 address"), cleanupCreated(ctx, clients.ec2, instanceID, securityGroupID, securityGroupName, keyName))
	}
	return provision.VM{ID: instanceID, RunID: run.ID, Location: run.Location, Address: *instance.PublicIpAddress, SSHUser: "ubuntu"}, nil
}

// Delete terminates an AWS instance and deletes its run-owned security group and key pair.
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
	var cleanupErr error
	cleanupErr = errors.Join(cleanupErr, deleteOwnedSecurityGroup(ctx, clients.ec2, vm.RunID))
	cleanupErr = errors.Join(cleanupErr, deleteOwnedKeyPair(ctx, clients.ec2, vm.RunID))
	return cleanupErr
}

func defaultNetwork(ctx context.Context, client ec2API) (string, string, error) {
	vpcs, err := client.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{Filters: []types.Filter{{Name: aws.String("is-default"), Values: []string{"true"}}}})
	if err != nil {
		return "", "", fmt.Errorf("find AWS default VPC: %w", err)
	}
	if vpcs == nil || len(vpcs.Vpcs) == 0 || vpcs.Vpcs[0].VpcId == nil {
		return "", "", errors.New("AWS region has no default VPC; create one before provisioning")
	}
	vpcID := *vpcs.Vpcs[0].VpcId
	subnets, err := client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{Filters: []types.Filter{
		{Name: aws.String("vpc-id"), Values: []string{vpcID}},
		{Name: aws.String("default-for-az"), Values: []string{"true"}},
		{Name: aws.String("state"), Values: []string{"available"}},
	}})
	if err != nil {
		return "", "", fmt.Errorf("find AWS default subnet: %w", err)
	}
	if subnets == nil || len(subnets.Subnets) == 0 {
		return "", "", errors.New("AWS default VPC has no available default subnet")
	}
	sort.Slice(subnets.Subnets, func(i, j int) bool {
		return aws.ToString(subnets.Subnets[i].AvailabilityZone) < aws.ToString(subnets.Subnets[j].AvailabilityZone)
	})
	for _, subnet := range subnets.Subnets {
		if subnet.SubnetId != nil && subnet.VpcId != nil && *subnet.VpcId == vpcID {
			return vpcID, *subnet.SubnetId, nil
		}
	}
	return "", "", errors.New("AWS default VPC has no valid default subnet")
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

func cleanupCreated(ctx context.Context, client ec2API, instanceID, securityGroupID, securityGroupName, keyName string) error {
	if instanceID != "" {
		if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}}); err != nil {
			return errors.Join(fmt.Errorf("terminate partially created AWS instance: %w", err), deleteKeyPair(ctx, client, keyName))
		}
		if err := client.WaitInstanceTerminated(ctx, instanceID); err != nil {
			return errors.Join(fmt.Errorf("wait for partially created AWS instance to terminate: %w", err), deleteKeyPair(ctx, client, keyName))
		}
	}
	var cleanupErr error
	cleanupErr = errors.Join(cleanupErr, deleteSecurityGroup(ctx, client, securityGroupID, securityGroupName))
	cleanupErr = errors.Join(cleanupErr, deleteKeyPair(ctx, client, keyName))
	return cleanupErr
}

func deleteSecurityGroup(ctx context.Context, client ec2API, id, name string) error {
	if id == "" {
		return nil
	}
	_, err := client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupId: aws.String(id)})
	if err != nil {
		return fmt.Errorf("delete AWS security group %q: %w", name, err)
	}
	return nil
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

func deleteOwnedSecurityGroup(ctx context.Context, client ec2API, runID string) error {
	name := resourceName(runID, "ssh")
	result, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{Filters: []types.Filter{{Name: aws.String("group-name"), Values: []string{name}}}})
	if err != nil {
		return fmt.Errorf("find AWS security group %q: %w", name, err)
	}
	if result == nil {
		return errors.New("AWS returned an empty security group result")
	}
	for _, group := range result.SecurityGroups {
		if tagValue(group.Tags, "cloudburst-run-id") != runID {
			return fmt.Errorf("refusing to delete unowned AWS security group %q", name)
		}
		if group.GroupId == nil {
			return fmt.Errorf("AWS security group %q is missing its ID", name)
		}
		if _, err := client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupId: group.GroupId}); err != nil {
			return fmt.Errorf("delete AWS security group %q: %w", name, err)
		}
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
