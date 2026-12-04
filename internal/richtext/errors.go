package richtext

// ValidationError names the rejected path and the RULE-2 code.
type ValidationError struct {
	Path string
	Code string
}

func (e ValidationError) Error() string { return e.Code + " at " + e.Path }
