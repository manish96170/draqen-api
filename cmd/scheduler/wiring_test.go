package main

import (
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestRunEnvHidesTheOwnerDSNAndLibpqCredentials(t *testing.T) {
	bootest.AssertRunEnvDenies(t, runEnv(&boot.Plan{Profile: db.ProfileScheduler}))
}

func TestMainHandsRunTheFilteredEnvironment(t *testing.T) {
	bootest.AssertMainRunsWithRunEnv(t, "main.go")
}
