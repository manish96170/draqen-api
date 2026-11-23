package obs

type badStringer struct{ s string }

func (b badStringer) String() string { return "secret=" + b.s }
