package tenantkms

import (
	"time"

	"github.com/google/uuid"
)

// BoundaryCache exposes the plain-key cache to the external boundary test (testkit imports tenantkms).
type BoundaryCache struct{ c dekCache }

func (b *BoundaryCache) Get(k string) error {
	_, _, _, err := b.c.get(k, time.Unix(0, 0))
	return err
}

func (b *BoundaryCache) Put(k string) error {
	return b.c.put(k, uuid.New(), []byte("k"), time.Unix(60, 0), time.Unix(0, 0), 0)
}

func (b *BoundaryCache) Len() int { return len(b.c.m) }
