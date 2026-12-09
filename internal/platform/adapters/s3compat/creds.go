package s3compat

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/manish96170/draqen-api/internal/platform/adapters/awssdk"
	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Credentials are the keys a reference resolves to. They live only inside the SDK credentials cache and are never logged or put in errors.
type Credentials struct {
	AccessKeyID, SecretAccessKey, SessionToken string
}

// Resolver turns objects.credentials_ref (a secret reference such as secretsmanager or ssm) into keys. It is called at the first signing
// and when the SDK cache expires, so a rotated secret is picked up without a restart.
type Resolver func(ctx context.Context, ref string) (Credentials, error)

// provider builds the SDK credentials source. With a ref the Resolver is used; without one the default chain of load is used (the
// instance or task role on the AWS profiles, which have no static keys at all).
func provider(ctx context.Context, ref string, r Resolver, load awssdk.Loader) (aws.CredentialsProvider, error) {
	if ref != "" {
		if r == nil {
			return nil, bad("credentials_ref needs a resolver")
		}
		return aws.NewCredentialsCache(aws.CredentialsProviderFunc(func(ctx context.Context) (aws.Credentials, error) {
			c, err := r(ctx, ref)
			if err != nil {
				return aws.Credentials{}, &ports.Error{Kind: ports.KindDenied, Port: "objectstore", Op: "credentials", Detail: "reference not resolved"}
			}
			if c.AccessKeyID == "" || c.SecretAccessKey == "" {
				return aws.Credentials{}, errors.New("empty credentials")
			}
			return aws.Credentials{AccessKeyID: c.AccessKeyID, SecretAccessKey: c.SecretAccessKey, SessionToken: c.SessionToken, Source: "draqen-ref"}, nil
		})), nil
	}
	if load == nil {
		return nil, bad("credentials_ref or a default loader is required")
	}
	ac, err := load(ctx)
	if err != nil || ac.Credentials == nil {
		return nil, &ports.Error{Kind: ports.KindUnavailable, Port: "objectstore", Op: "s3compat", Detail: "default credentials not loaded"}
	}
	return ac.Credentials, nil
}
