package obs

// newMetrics builds the EMF sink: namespace Draqen/<stage> (F27 12.3) unless WithNamespace is set, "Draqen" when there is no stage.
func newMetrics(c *config) Metrics {
	ns := c.ns
	if ns == "" {
		ns = "Draqen"
		if c.stage != "" {
			ns += "/" + c.stage
		}
	}
	return NewEMF(EMFConfig{Namespace: ns, Out: c.out, Level: c.level, Clock: c.clk})
}
