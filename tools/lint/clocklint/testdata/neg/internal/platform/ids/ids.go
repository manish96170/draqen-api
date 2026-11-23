package ids

import (
	"math/rand"

	"github.com/google/uuid"
)

func New() uuid.UUID { _ = rand.Int(); return uuid.New() }
