package customers

// Band names (customers.health_band).
const (
	BandGood   = "good"
	BandWatch  = "watch"
	BandAtRisk = "at_risk"
)

// HealthMargin is the hysteresis of RULE-32: a customer leaves its band only when the score passes the threshold by this many points.
const HealthMargin = 2

// HealthBand is the band of a score given the previous band ("" on the first computation: plain thresholds). Boundaries, pinned by the table test:
// the plain bands are inclusive (score == healthy_min is good, == watch_min is watch); leaving needs the threshold passed by 2, so from good a score of
// healthy_min-2 leaves and healthy_min-1 stays; from watch healthy_min+2 enters good and watch_min-2 enters at_risk; from at_risk watch_min+2 enters
// watch and healthy_min+2 jumps straight to good. A direct two-band jump is allowed.
func HealthBand(score int, prev string, b HealthBands) string {
	up, down := b.HealthyMin+HealthMargin, b.WatchMin-HealthMargin
	switch prev {
	case BandGood:
		switch {
		case score > b.HealthyMin-HealthMargin:
			return BandGood
		case score <= down:
			return BandAtRisk
		}
		return BandWatch
	case BandWatch:
		switch {
		case score >= up:
			return BandGood
		case score <= down:
			return BandAtRisk
		}
		return BandWatch
	case BandAtRisk:
		switch {
		case score >= up:
			return BandGood
		case score >= b.WatchMin+HealthMargin:
			return BandWatch
		}
		return BandAtRisk
	}
	switch {
	case score >= b.HealthyMin:
		return BandGood
	case score >= b.WatchMin:
		return BandWatch
	}
	return BandAtRisk
}

// IsCrossing reports an ESTABLISHED band changing: a first computation (no previous band) and a null score emit nothing.
func IsCrossing(prevBand string, score *int, band string) bool {
	return prevBand != "" && score != nil && band != "" && band != prevBand
}
