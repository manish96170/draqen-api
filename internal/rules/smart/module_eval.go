package smart

import (
	"context"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Provider resolves the name segments of a path (`issue.assignees`, never an index) to a Value. ok=false means the
// leaf does not exist. Index and object-key segments after the returned value are walked by the evaluator.
//
// Lookup receives a context that ends when the evaluation budget does (or when Env.Ctx ends). A provider MUST honour
// it and return promptly. The evaluator does not trust that: it stops waiting at the deadline and returns the
// budget error (see callProvider). Errors and panics of a provider are reported by class only; their text never
// reaches Error.Detail.
type Provider interface {
	Lookup(ctx context.Context, path []Seg) (v Value, ok bool, err error)
}

// Env is the evaluation environment of one rule run.
type Env struct {
	Provider Provider
	Budget   *Budget         // shared by every template of the run; nil starts a fresh 50 ms budget on the system clock
	External bool            // the sink audience is external: an internal-tainted result is refused at runtime
	Zone     *time.Location  // default zone of `date`; nil is UTC
	Ctx      context.Context // parent of the lookup context; nil is Background
}

func (e *Env) zone() *time.Location {
	if e.Zone == nil {
		return time.UTC
	}
	return e.Zone
}

// Result is the outcome of one template.
type Result struct {
	Text     string
	Native   any  // set when Typed: int64, float64, bool or a uuid string
	Typed    bool // typed passthrough: the template is exactly one expression and keeps its native type
	Taint    Taint
	Warnings []Warning
}

type state struct {
	env   *Env
	sink  Sink
	ctx   context.Context
	b     *Budget
	warns []Warning
	cur   *Expr
}

func (s *state) warn(code, detail string) {
	s.warns = append(s.warns, Warning{Code: code, Path: PathString(s.cur.Path), Detail: detail})
}

// Eval renders the template for a sink. Resolved values are data: they are never parsed, so `{{` inside a value is
// never evaluated (RULE-23). A missing value renders empty and adds a warning; `required` turns it into an error.
func (t *Template) Eval(env *Env, sink Sink) (Result, error) {
	if !sink.Valid() {
		return Result{}, errAt(CodeSyntax, 0, "unknown sink %q", sink)
	}
	s := &state{env: env, sink: sink, b: env.Budget}
	if s.b == nil {
		s.b = NewBudget(clock.System())
	}
	if errs := t.sinkErrors(sink); len(errs) > 0 {
		return Result{}, errs[0]
	}
	if s.b.Remaining() < 0 {
		return Result{}, errAt(CodeBudget, 0, "evaluation budget of %s exceeded", TimeBudget)
	}
	parent := env.Ctx
	if parent == nil {
		parent = context.Background()
	}
	var cancel context.CancelFunc
	s.ctx, cancel = context.WithTimeout(parent, s.b.Remaining())
	defer cancel()
	var sb strings.Builder
	res := Result{}
	for _, p := range t.Parts {
		if p.Expr == nil {
			sb.WriteString(p.Text)
			continue
		}
		v, err := s.evalExpr(p.Expr)
		if err != nil {
			return Result{}, err
		}
		if v.Kind != KMissing {
			res.Taint = max(res.Taint, taintOf(v))
		}
		sb.WriteString(s.render(v))
		if sb.Len() > MaxOutputBytes {
			return Result{}, errAt(CodeLimit, p.Expr.Pos, "output larger than %d bytes", MaxOutputBytes)
		}
		if len(t.Parts) == 1 {
			res.Native, res.Typed = passthrough(p.Expr, v)
		}
	}
	res.Text, res.Warnings = sb.String(), s.warns
	if sink == SinkHTML {
		if err := t.finalURLCheck(res.Text); err != nil {
			return Result{}, err
		}
	}
	return res, nil
}

// Render parses and evaluates in one call (no parse cache). It is the RenderSmart of the F18 interface list.
func Render(tpl string, env *Env, sink Sink) (string, []Warning, error) {
	t, err := Parse(tpl)
	if err != nil {
		return "", nil, err
	}
	r, err := t.Eval(env, sink)
	return r.Text, r.Warnings, err
}
