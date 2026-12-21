//go:build dbtest

package customers_test

import (
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

func TestTwoCreatorsOfOneNameExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "racename")
	r := l.r
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, customers.CreateLockKey(r.ws))
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.svc.Create(deadline(t, r), r.actor("admin"), customers.CreateInput{Name: "Same Name"})
			errs <- err
		}()
	}
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	close(errs)
	won, lost := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			won++
		case code(err) == customers.CodeNameTaken:
			lost++
		default:
			t.Fatalf("unexpected: %v", err)
		}
	}
	if won != 1 || lost != 1 || r.ownerInt(t, `SELECT count(*) FROM customers WHERE lower(name) = 'same name'`) != 1 {
		t.Fatalf("won %d lost %d", won, lost)
	}
}

func TestTwoCreatorsAtTheLimitAdmitExactlyOne(t *testing.T) {
	l := newLockRig(t, "racelimit")
	r := l.r
	r.limit.Store(1)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, customers.CreateLockKey(r.ws))
	var wg sync.WaitGroup
	res := make(chan error, 2)
	for _, n := range []string{"One", "Two"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.svc.Create(deadline(t, r), r.actor("admin"), customers.CreateInput{Name: n})
			res <- err
		}()
	}
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	close(res)
	ok := 0
	for err := range res {
		if err == nil {
			ok++
		}
	}
	if ok != 1 || r.ownerInt(t, `SELECT count(*) FROM customers`) != 1 {
		t.Fatalf("%d admitted", ok)
	}
}
