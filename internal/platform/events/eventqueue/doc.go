// Package eventqueue joins the event relay and consumer runtime of package events to a queue.Queue.
//
// Owner feature: F00 (U13). It exists because package queue imports events (job.* events and the in-transaction publish), so package events
// cannot import queue: events defines the ports (Publisher, Dispatcher.Deliver) and this package adapts them to queue.Message, queue.Handler
// and queue.Permanent. It holds no logic of its own.
package eventqueue
