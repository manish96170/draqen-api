//go:build dbtest

package security

// Views of the public schema that run with the rights of the constrained definer (viewAllow).
var _ = addViews(map[string]string{
	"public.feature_flags_effective": "effective flags of the context workspace plus instance defaults, owned by the constrained definer",
	"public.instance_config_public":  "the public non-secret instance configuration, owned by the constrained definer",
})
