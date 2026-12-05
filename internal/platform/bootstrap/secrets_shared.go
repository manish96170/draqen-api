package bootstrap

import "sync"

// SecretsHolder is implemented by an SSM client that keeps its own cache for the life of the process (one cold start). BuildWith uses it by
// default, so every BuildWith that gets the same client reads each parameter once. The cache lives on the client, not in a package variable:
// tenantctxlint forbids package state written outside start-up.
type SecretsHolder interface {
	SSMAPI
	Secrets() *Secrets
}

// SSMCache wraps an SSM client with its per-process cache. The binary creates one at start-up and passes it as Options.SSM.
type SSMCache struct {
	SSMAPI
	once sync.Once
	sec  *Secrets
}

func NewSSMCache(api SSMAPI) *SSMCache { return &SSMCache{SSMAPI: api} }

// Secrets returns the cache of the wrapped client, created on first use. A fresh SSMCache is a fresh cache (tests).
func (c *SSMCache) Secrets() *Secrets {
	c.once.Do(func() { c.sec = NewSecrets(c.SSMAPI) })
	return c.sec
}

// defaultSecrets is the cache BuildWith uses when Options.Secrets is nil.
func defaultSecrets(api SSMAPI) *Secrets {
	if h, ok := api.(SecretsHolder); ok {
		return h.Secrets()
	}
	return NewSecrets(api)
}
