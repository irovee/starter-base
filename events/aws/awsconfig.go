package aws

import (
	"context"
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/irovee/starter-base/events"
)

// loadAWSConfigFromEvents resolves SDK config for SNS/SQS adapters.
// EVENT_AWS_ENDPOINT targets SNS/SQS-compatible local substitutes; production
// leaves it empty. When an endpoint is set without explicit credentials, dummy
// substitute credentials are supplied so emulators accept signed requests.
func loadAWSConfigFromEvents(ctx context.Context, cfg events.Config) (aws.Config, error) {
	options := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(cfg.AWSRegion)}
	if strings.TrimSpace(cfg.AWSEndpoint) != "" {
		options = append(options, awsconfig.WithBaseEndpoint(strings.TrimSpace(cfg.AWSEndpoint)))
		if strings.TrimSpace(os.Getenv("AWS_ACCESS_KEY_ID")) == "" && strings.TrimSpace(os.Getenv("AWS_SECRET_ACCESS_KEY")) == "" {
			options = append(options, awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider("test", "test", "")))
		}
	}
	return awsconfig.LoadDefaultConfig(ctx, options...)
}
