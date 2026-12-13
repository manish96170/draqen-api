package main

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// physicalID is the stable id a Create gives the migrate custom resource. Update and Delete answer with the id they were sent, which the CDK
// Provider requires.
const physicalID = "draqen-migrate"

// isMigrateProfile: DB_PROFILE=migrate selects this profile instead of the HTTP adapter (the function holds the migration DSN only).
func isMigrateProfile(getenv func(string) string) bool {
	return getenv("DB_PROFILE") == string(db.ProfileMigrate)
}

// runMigrateProfile serves the migrate custom resource from the Runtime API. Create and Update run `migrate up` (expand; contract only when
// the resource asks); Delete does nothing (a stack delete never runs a down). A failed migration fails the invocation, so CloudFormation
// rolls the deploy back before traffic shifts, and the schema is as the last successful file left it.
func runMigrateProfile(ctx context.Context, in boot.Inputs, hc *http.Client, run boot.MigrateRun) int {
	return serveMigrateProfile(ctx, in, hc, run, nil)
}

// serveMigrateProfile is runMigrateProfile with the action backend injectable: nil builds the production one from the environment on the first
// action event, so a deploy that only sends custom-resource events never reads the bootstrap settings.
func serveMigrateProfile(ctx context.Context, in boot.Inputs, hc *http.Client, run boot.MigrateRun, backend migrate.Backend) int {
	lookup := in.Lookup
	api, _ := lookup("AWS_LAMBDA_RUNTIME_API")
	rt := boot.Runtime{API: api, Client: hc, Out: in.Out}
	if api == "" {
		boot.Report(in.Out, "lambda: not running inside Lambda", &boot.SafeError{Class: "environment", Msg: "AWS_LAMBDA_RUNTIME_API is not set"})
		return 2
	}
	if _, err := bootstrap.LoadFrom(lookup, db.ProfileMigrate); err != nil {
		rt.InitError(ctx, "lambda: invalid migrate configuration", err)
		return 2
	}
	h := migrateInvoke(boot.Typed(func(ctx context.Context, ev customResourceEvent) (customResourceResult, error) {
		return handleEvent(ctx, in, run, ev)
	}), actionInvoke(in, backend))
	if err := boot.RunLambda(ctx, rt, h); err != nil {
		boot.Report(in.Out, "lambda: runtime loop failed", err)
		return 1
	}
	return 0
}

// handleEvent: only Create and Update reach the database, and only after the properties parsed. Delete is a no-op that answers with the
// incoming physical id and never reads the properties. Any other or missing RequestType is an error that touches nothing.
func handleEvent(ctx context.Context, in boot.Inputs, run boot.MigrateRun, ev customResourceEvent) (customResourceResult, error) {
	if ev.Tick != "" {
		return handleTick(ctx, in, nil, ev)
	}
	id := ev.PhysicalResourceID
	if id == "" {
		id = physicalID
	}
	res := customResourceResult{PhysicalResourceID: id, Data: map[string]any{}}
	switch ev.RequestType {
	case "Delete":
		return res, nil
	case "Create":
		res.PhysicalResourceID = physicalID
	case "Update":
	default:
		return customResourceResult{}, badEvent("RequestType must be Create, Update or Delete")
	}
	props, err := parseProperties(ev.Properties)
	if err != nil {
		return customResourceResult{}, err
	}
	recs, err := boot.MigrateUp(ctx, in, run, bool(props.Contract))
	res.Data["Applied"] = len(recs)
	return res, err
}
