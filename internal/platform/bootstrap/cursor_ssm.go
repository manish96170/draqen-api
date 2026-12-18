package bootstrap

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/secretstore"
)

// ssmSecretStore serves the ssm scheme of secretstore.Store over the SSM cache BuildWith already uses, until the real adapter of F27 (I06)
// exists. The path of the reference is the parameter name. It never puts a value, a name or the SSM error text into an error.
type ssmSecretStore struct{ sec *Secrets }

func (ssmSecretStore) Provider() string            { return "aws" }
func (ssmSecretStore) Caps() ports.Caps            { return ports.NewCaps(nil, nil) }
func (ssmSecretStore) Probe(context.Context) error { return nil }

func (s ssmSecretStore) Get(ctx context.Context, ref string) ([]byte, error) {
	r, err := secretstore.ParseRef(ref)
	if err != nil {
		return nil, err
	}
	if r.Scheme != secretstore.SchemeSSM {
		return nil, ports.Unsupported("secretstore", "Get", "scheme "+r.Scheme+" not served")
	}
	if s.sec == nil {
		return nil, ports.Invalid("secretstore", "Get", "no ssm client")
	}
	got, err := s.sec.Get(ctx, r.Path)
	if err != nil {
		return nil, ports.Sanitize("secretstore", "Get", err)
	}
	return []byte(got[r.Path]), nil
}

func kindOf(err error) string { return string(ports.KindOf(err)) }
