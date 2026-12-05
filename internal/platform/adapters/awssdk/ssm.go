package awssdk

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

// SSMClient is the one SDK call SSM needs; *ssm.Client satisfies it.
type SSMClient interface {
	GetParameters(ctx context.Context, in *ssm.GetParametersInput, opts ...func(*ssm.Options)) (*ssm.GetParametersOutput, error)
}

// SSM implements bootstrap.SSMAPI over GetParameters with decryption. A name SSM does not return is absent from the result; a value is
// never put into an error.
type SSM struct{ C SSMClient }

func (s SSM) GetParameters(ctx context.Context, names []string) (map[string]string, error) {
	if s.C == nil {
		return nil, errors.New("awssdk: no SSM client")
	}
	out, err := s.C.GetParameters(ctx, &ssm.GetParametersInput{Names: names, WithDecryption: ptr(true)})
	if err != nil {
		return nil, errors.New("awssdk: ssm GetParameters failed: " + errClass(err))
	}
	got := make(map[string]string, len(out.Parameters))
	for _, p := range out.Parameters {
		if p.Name != nil && p.Value != nil {
			got[*p.Name] = *p.Value
		}
	}
	return got, nil
}

func ptr[T any](v T) *T { return &v }
