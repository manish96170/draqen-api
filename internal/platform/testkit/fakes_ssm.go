package testkit

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

var (
	_ bootstrap.SSMAPI        = (*SSM)(nil)
	_ bootstrap.SecretsHolder = (*bootstrap.SSMCache)(nil)
)

// SSM is an in-memory Parameter Store: Params maps a parameter name to its value, Calls records every batch asked for.
type SSM struct {
	mu     sync.Mutex
	Params map[string]string
	Calls  [][]string
}

func (s *SSM) GetParameters(_ context.Context, names []string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Calls = append(s.Calls, append([]string(nil), names...))
	out := map[string]string{}
	for _, n := range names {
		if v, ok := s.Params[n]; ok {
			out[n] = v
		}
	}
	return out, nil
}
