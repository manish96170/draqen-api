package main

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// physicalID is the stable id of the migrate custom resource: an Update never replaces it, so a Delete never has anything to undo.
const physicalID = "draqen-migrate"

// customResourceEvent is the part of a CloudFormation custom-resource event (CDK Provider onEvent) the profile reads.
type customResourceEvent struct {
	RequestType        string `json:"RequestType"` // Create, Update or Delete
	PhysicalResourceID string `json:"PhysicalResourceId"`
	Properties         struct {
		Contract bool `json:"Contract"` // also run contract files behind their gate; never set by the expand deploy
	} `json:"ResourceProperties"`
}

type customResourceResult struct {
	PhysicalResourceID string         `json:"PhysicalResourceId"`
	Data               map[string]any `json:"Data"`
}

// isMigrateProfile: DB_PROFILE=migrate selects this profile instead of the HTTP adapter (the function holds the migration DSN only).
func isMigrateProfile(getenv func(string) string) bool {
	return getenv("DB_PROFILE") == string(db.ProfileMigrate)
}

// runMigrateProfile serves the migrate custom resource from the Runtime API. Create and Update run `migrate up` (expand; contract only when
// the resource asks); Delete does nothing (a stack delete never runs a down). A failed migration fails the invocation, so CloudFormation
// rolls the deploy back before traffic shifts, and the schema is as the last successful file left it.
func runMigrateProfile(ctx context.Context, in boot.Inputs, hc *http.Client, run boot.MigrateRun) int {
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
	h := boot.Typed(func(ctx context.Context, ev customResourceEvent) (customResourceResult, error) {
		res := customResourceResult{PhysicalResourceID: physicalID, Data: map[string]any{}}
		if ev.RequestType == "Delete" {
			return res, nil
		}
		recs, err := boot.MigrateUp(ctx, in, run, ev.Properties.Contract)
		res.Data["Applied"] = len(recs)
		return res, err
	})
	if err := boot.RunLambda(ctx, rt, h); err != nil {
		boot.Report(in.Out, "lambda: runtime loop failed", err)
		return 1
	}
	return 0
}
