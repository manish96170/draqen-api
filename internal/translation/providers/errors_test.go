package providers_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		err   error
		want  providers.Class
		retry bool
		count bool
	}{
		{nil, providers.ClassNone, false, false},
		{providers.ErrTransient, providers.ClassTransient, true, true},
		{fmt.Errorf("wrap: %w", providers.ErrTransient), providers.ClassTransient, true, true},
		{providers.ErrQuota, providers.ClassQuota, false, false},
		{providers.ErrAuth, providers.ClassAuth, false, false},
		{providers.ErrBadLang, providers.ClassBadLang, false, false},
		{providers.ErrUnsupported, providers.ClassUnsupported, false, false},
		{providers.ErrTooLarge, providers.ClassTooLarge, false, false},
		{context.Canceled, providers.ClassCanceled, false, false},
		{context.DeadlineExceeded, providers.ClassTransient, true, true},
		{fmt.Errorf("boom"), providers.ClassTransient, true, true},
	}
	for _, c := range cases {
		got := providers.Classify(c.err)
		if got != c.want || got.Retryable() != c.retry || got.CountsForBreaker() != c.count {
			t.Errorf("%v: class %d retry %v count %v", c.err, got, got.Retryable(), got.CountsForBreaker())
		}
	}
}
