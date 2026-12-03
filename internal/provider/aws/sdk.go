package aws

import (
	"context"
	"log/slog"
	"time"

	aws "github.com/aws/aws-sdk-go-v2/aws/middleware"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/smithy-go/middleware"
)

type sdkFactory struct {
	logger *slog.Logger
}

func (f sdkFactory) Load(ctx context.Context, region string) (clients, error) {
	cfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion(region),
		config.WithAPIOptions([]func(*middleware.Stack) error{func(stack *middleware.Stack) error {
			return stack.Finalize.Insert(apiCallLogger(f), "Retry", middleware.After)
		}}),
	)
	if err != nil {
		return clients{}, err
	}
	return clients{ec2: ec2SDK{client: ec2.NewFromConfig(cfg)}, ssm: ssmSDK{client: ssm.NewFromConfig(cfg)}}, nil
}

type apiCallLogger struct {
	logger *slog.Logger
}

func (apiCallLogger) ID() string { return "CloudburstAPICallLogger" }

func (m apiCallLogger) HandleFinalize(ctx context.Context, input middleware.FinalizeInput, next middleware.FinalizeHandler) (middleware.FinalizeOutput, middleware.Metadata, error) {
	started := time.Now()
	output, metadata, err := next.HandleFinalize(ctx, input)
	m.logger.DebugContext(ctx, "AWS API call",
		"service", aws.GetServiceID(ctx),
		"operation", aws.GetOperationName(ctx),
		"duration", time.Since(started),
		"succeeded", err == nil,
	)
	return output, metadata, err
}

type ec2SDK struct {
	client *ec2.Client
}

func (s ec2SDK) DescribeVpcs(ctx context.Context, input *ec2.DescribeVpcsInput) (*ec2.DescribeVpcsOutput, error) {
	return s.client.DescribeVpcs(ctx, input)
}

func (s ec2SDK) DescribeSubnets(ctx context.Context, input *ec2.DescribeSubnetsInput) (*ec2.DescribeSubnetsOutput, error) {
	return s.client.DescribeSubnets(ctx, input)
}

func (s ec2SDK) ImportKeyPair(ctx context.Context, input *ec2.ImportKeyPairInput) (*ec2.ImportKeyPairOutput, error) {
	return s.client.ImportKeyPair(ctx, input)
}

func (s ec2SDK) RunInstances(ctx context.Context, input *ec2.RunInstancesInput) (*ec2.RunInstancesOutput, error) {
	return s.client.RunInstances(ctx, input)
}

func (s ec2SDK) DescribeInstances(ctx context.Context, input *ec2.DescribeInstancesInput) (*ec2.DescribeInstancesOutput, error) {
	return s.client.DescribeInstances(ctx, input)
}

func (s ec2SDK) WaitInstanceRunning(ctx context.Context, instanceID string) error {
	return ec2.NewInstanceRunningWaiter(s.client).Wait(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{instanceID}}, 10*time.Minute)
}

func (s ec2SDK) TerminateInstances(ctx context.Context, input *ec2.TerminateInstancesInput) (*ec2.TerminateInstancesOutput, error) {
	return s.client.TerminateInstances(ctx, input)
}

func (s ec2SDK) WaitInstanceTerminated(ctx context.Context, instanceID string) error {
	return ec2.NewInstanceTerminatedWaiter(s.client).Wait(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{instanceID}}, 10*time.Minute)
}

func (s ec2SDK) DescribeSecurityGroups(ctx context.Context, input *ec2.DescribeSecurityGroupsInput) (*ec2.DescribeSecurityGroupsOutput, error) {
	return s.client.DescribeSecurityGroups(ctx, input)
}

func (s ec2SDK) DescribeKeyPairs(ctx context.Context, input *ec2.DescribeKeyPairsInput) (*ec2.DescribeKeyPairsOutput, error) {
	return s.client.DescribeKeyPairs(ctx, input)
}

func (s ec2SDK) DeleteKeyPair(ctx context.Context, input *ec2.DeleteKeyPairInput) (*ec2.DeleteKeyPairOutput, error) {
	return s.client.DeleteKeyPair(ctx, input)
}

type ssmSDK struct {
	client *ssm.Client
}

func (s ssmSDK) GetParameter(ctx context.Context, input *ssm.GetParameterInput) (*ssm.GetParameterOutput, error) {
	return s.client.GetParameter(ctx, input)
}
