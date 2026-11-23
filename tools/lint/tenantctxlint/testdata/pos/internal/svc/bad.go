package svc

import "github.com/google/uuid"

var _ = uuid.New

var currentWorkspace uuid.UUID

func Remember(id uuid.UUID) { currentWorkspace = id }
