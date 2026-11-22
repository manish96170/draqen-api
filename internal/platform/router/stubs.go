package router

const stub = "router: not implemented (F00-U08)"

// Bind decodes the JSON body strictly (DisallowUnknownFields), size-capped; errors are *apperr.Error validation_failed.
func (r *Request) Bind(v any) error { panic(stub) }

// Page reads first/after/order_by/count; last and before are rejected (forward only).
func (r *Request) Page() (Pagination, error) { panic(stub) }

// ExpectedVersion reads the body field expected_version.
func (r *Request) ExpectedVersion() (*int, error) { panic(stub) }

func JSON(status int, v any) *Response { panic(stub) }

func Created(v any) *Response { panic(stub) }

func NoContent() *Response { panic(stub) }

func Accepted(v any) *Response { panic(stub) }

// Chain returns the fixed middleware order (see doc.go).
func Chain(cfg Deps) []Middleware { panic(stub) }
