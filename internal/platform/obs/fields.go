package obs

import (
	"context"
	"log/slog"
)

// The log field names of F27 12.2. Always-fields (ts, level, msg, service, stage, release, request_id, trace_id, cold_start,
// aws_request_id) are written by the logger; the rest are request, worker and scheduler fields that callers pass as attributes.
// Policy notes: "error" is the spec name; the U22 policy reduces an error value to its Go type (and code), never its message, so the line has
// the type, not the text. "stack" is ERROR only and sanitised: the caller passes StackAttr (stack.go), the only value the policy keeps under that key; a plain string
// under "stack" is still omitted and the handler drops the attribute below ERROR. Every string-valued one is allow-listed in log_policy.go (safeKeys or a safe suffix); numbers and booleans always pass.
const (
	FieldTS           = "ts"
	FieldLevel        = "level"
	FieldMsg          = "msg"
	FieldStage        = "stage"
	FieldRelease      = "release"
	FieldRequestID    = "request_id"
	FieldTraceID      = "trace_id"
	FieldWorkspaceID  = "workspace_id"
	FieldUserID       = "user_id"
	FieldActorType    = "actor_type"
	FieldRoute        = "route"
	FieldError        = "error"
	FieldStack        = "stack"
	FieldService      = "service"
	FieldColdStart    = "cold_start"
	FieldAWSRequestID = "aws_request_id"
	FieldMethod       = "method"
	FieldStatus       = "status"
	FieldDurationMS   = "duration_ms"
	FieldBytesOut     = "bytes_out"
	FieldCostUnits    = "cost_units"
	FieldRateRemain   = "ratelimit_remaining"
	FieldAPIKeyID     = "api_key_id"
	FieldDBMS         = "db_ms"
	FieldDBQueries    = "db_queries"
	FieldDBPoolWaitMS = "db_pool_wait_ms"
	FieldAuthzMS      = "authz_decision_ms"
	FieldErrorCode    = "error_code"
	FieldErrorType    = "error_type"
	FieldReplay       = "idempotent_replay"
	FieldQueue        = "queue"
	FieldEventID      = "event_id"
	FieldEventType    = "event_type"
	FieldJobID        = "job_id"
	FieldKind         = "kind"
	FieldAttempt      = "attempt"
	FieldBatchSize    = "batch_size"
	FieldLagMS        = "lag_ms"
	FieldHandler      = "handler"
	FieldOutcome      = "outcome"
	FieldTick         = "tick"
	FieldTickOutcome  = "tick_outcome"
	FieldRowsClaimed  = "rows_claimed"
)

// AllFields lists every Field* constant (fields_test.go proves it is complete by parsing this file; the golden test proves each is
// written). Add a constant here and to the golden fixture together.
var AllFields = []string{FieldTS, FieldLevel, FieldMsg, FieldStage, FieldRelease, FieldRequestID, FieldTraceID, FieldWorkspaceID, FieldUserID,
	FieldActorType, FieldRoute, FieldError, FieldStack, FieldService, FieldColdStart, FieldAWSRequestID, FieldMethod, FieldStatus, FieldDurationMS,
	FieldBytesOut, FieldCostUnits, FieldRateRemain, FieldAPIKeyID, FieldDBMS, FieldDBQueries, FieldDBPoolWaitMS, FieldAuthzMS, FieldErrorCode,
	FieldErrorType, FieldReplay, FieldQueue, FieldEventID, FieldEventType, FieldJobID, FieldKind, FieldAttempt, FieldBatchSize, FieldLagMS,
	FieldHandler, FieldOutcome, FieldTick, FieldTickOutcome, FieldRowsClaimed}

// AlwaysFields are the keys every log line carries when known (trace_id and aws_request_id only when present).
var AlwaysFields = []string{FieldTS, FieldLevel, FieldMsg, FieldService, FieldStage, FieldRelease, FieldRequestID, FieldTraceID, FieldColdStart, FieldAWSRequestID}

type coldKey struct{}

type awsReqKey struct{}

// WithColdStart marks ctx as the first invocation of this execution environment (log field cold_start).
func WithColdStart(ctx context.Context, cold bool) context.Context {
	return context.WithValue(ctx, coldKey{}, cold)
}

// WithAWSRequestID records the Lambda invocation id (log field aws_request_id); the Lambda adapter in main sets it.
func WithAWSRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, awsReqKey{}, id)
}

// WorkerAttrs are the worker/job fields of 12.2 as attributes (zero values omitted).
func WorkerAttrs(queue, eventType, outcome string, attempt int) []any {
	var a []any
	for _, kv := range []struct{ k, v string }{{FieldQueue, queue}, {FieldEventType, eventType}, {FieldOutcome, outcome}} {
		if kv.v != "" {
			a = append(a, slog.String(kv.k, kv.v))
		}
	}
	if attempt > 0 {
		a = append(a, slog.Int(FieldAttempt, attempt))
	}
	return a
}
