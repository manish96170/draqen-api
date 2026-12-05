// Package adapters provides the Lambda and server adapters: apigw (API Gateway HTTP API v2 and Function URL), sqs (partial batch
// response), eventbridge (scheduler tick) and http (graceful shutdown), plus lambdaenv.
//
// Owner feature: F00 (docs/features/F00-platform-kit.md section 2.2). Files <= 150 lines. The event types are own structs with the
// JSON of the Lambda events, so no AWS module is linked; the runtime wiring is cmd/lambda (U24).
package adapters
