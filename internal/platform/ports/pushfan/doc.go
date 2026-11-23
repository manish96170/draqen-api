// Package pushfan is the realtime fan-out port: publish an event to a channel, subscribe in process (portability.md section 3.8).
//
// Owner feature: F27 (unit I47). Interface and in-memory Fake only; inproc-sse, inproc-ws, aws-apigw-ws and aws-function-url-sse are
// transports registered by F17 and F12 units. The database stays the source of truth: an event is a hint to refetch, so delivery is
// at most once and a slow subscriber is dropped (its channel is closed) rather than blocking Publish. Event data never carries secrets.
package pushfan
