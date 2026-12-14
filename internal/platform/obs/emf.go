package obs

import "regexp"

// Stages are the deploy stages (deploy/cdk config STAGES). The permission boundary allows PutMetricData only in namespace Draqen/<stage>.
var Stages = []string{"dev", "staging", "prod"}

var reName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func validStage(s string) bool {
	for _, st := range Stages {
		if s == st {
			return true
		}
	}
	return false
}

// MetricsNamespace is Draqen/<stage> (F27 12.3); there is no override.
func MetricsNamespace(stage string) string { return "Draqen/" + stage }

func newMetrics(c *config) Metrics {
	return NewEMF(EMFConfig{Namespace: MetricsNamespace(c.stage), Out: c.out, Level: c.level, Clock: c.clk})
}
