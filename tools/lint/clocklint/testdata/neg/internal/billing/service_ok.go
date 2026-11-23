package billing

import (
	crand "crypto/rand"
	"time"

	"github.com/google/uuid"
)

const timeout = 5 * time.Second

func ok(now func() time.Time, b []byte) (uuid.UUID, time.Time) {
	_, _ = crand.Read(b)
	id, _ := uuid.Parse("00000000-0000-0000-0000-000000000000")
	_ = uuid.NewSHA1(id, b)
	return id, now().Add(time.Minute)
}
