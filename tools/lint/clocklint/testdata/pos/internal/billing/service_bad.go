package billing

import (
	"math/rand"
	r2 "math/rand/v2"
	"time"

	"github.com/google/uuid"
)

func bad() {
	_ = time.Now()
	_ = time.Since(time.Time{})
	_ = rand.Intn(3)
	_ = r2.IntN(3)
	_ = uuid.New()
	_ = uuid.NewString()
	f := time.Now
	_ = f
}
