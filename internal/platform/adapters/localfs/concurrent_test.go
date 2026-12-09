package localfs

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func TestParallelPutsOfOneKeyLeaveOneWholeValue(t *testing.T) {
	s, _, root := newStore(t)
	var wg sync.WaitGroup
	vals := map[string]bool{}
	for i := 0; i < 16; i++ {
		v := strings.Repeat(string(rune('a'+i)), 100000)
		vals[v] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Put(bg, objectstore.Files, "k", strings.NewReader(v), objectstore.PutOpts{}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if !vals[getS(t, s, "k")] {
		t.Fatal("torn or mixed value")
	}
	if got := tmpFiles(t, root); len(got) != 0 {
		t.Fatalf("temp files left: %v", got)
	}
}

func TestCreateOnlyRaceHasExactlyOneWinner(t *testing.T) {
	for _, o := range []objectstore.PutOpts{{IfNoneMatch: true}, {RetainUntil: t0.Add(time.Hour)}} {
		s, _, _ := newStore(t)
		var wins, conflicts atomic.Int32
		var wg sync.WaitGroup
		for i := 0; i < 24; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := s.Put(bg, objectstore.Files, "k", strings.NewReader(fmt.Sprint(i)), o)
				switch ports.KindOf(err) {
				case "":
					wins.Add(1)
				case ports.KindConflict:
					conflicts.Add(1)
				default:
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		if wins.Load() != 1 || conflicts.Load() != 23 {
			t.Fatalf("%+v: wins=%d conflicts=%d", o, wins.Load(), conflicts.Load())
		}
	}
}

func TestPutDeleteListHeadMixIsRaceFree(t *testing.T) {
	s, _, _ := newStore(t)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			k := fmt.Sprintf("k/%d", i%4)
			_, _ = s.Put(bg, objectstore.Files, k, strings.NewReader("x"), objectstore.PutOpts{})
			_, _, _ = s.List(bg, objectstore.Files, "k/", "", 10)
			_, _ = s.Head(bg, objectstore.Files, k)
			_ = s.Delete(bg, objectstore.Files, k)
		}()
	}
	wg.Wait()
}
