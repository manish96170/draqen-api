package obs

import (
	"context"
	"log/slog"
)

// The log field names of F27 12.2. Always-fields (ts, level, msg, service, stage, release, request_id, trace_id, cold_start,
// aws_request_id) are written by the logger; the rest are request, worker and scheduler fields that callers pass as attributes.
// Every string-valued one is allow-listed in log_policy.go (safeKeys or a safe suffix); numbers and booleans always pass.
const (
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

// AlwaysFields are the keys every log line carries when known (trace_id and aws_request_id only when present).
var AlwaysFields = []string{"ts", "level", "msg", FieldService, "stage", "release", "request_id", "trace_id", FieldColdStart, FieldAWSRequestID}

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
