package main

import (
	"flag"
	"io"
	"slices"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
)

type role string

const (
	roleEvents role = "events"
	roleJobs   role = "jobs"
)

// parseRole reads --role=events|jobs, else WORKER_ROLE (a Lambda has no arguments). There is no default: a worker that guesses its queues
// would consume the wrong ones.
func parseRole(args []string, getenv func(string) string) (role, error) {
	fl := flag.NewFlagSet("worker", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	v := fl.String("role", getenv("WORKER_ROLE"), "events or jobs")
	if err := fl.Parse(args); err != nil {
		return "", &boot.SafeError{Class: "role", Msg: "worker: the arguments are not valid; use --role=events|jobs", Cause: err}
	}
	if r := role(*v); r == roleEvents || r == roleJobs {
		return r, nil
	}
	return "", &boot.SafeError{Class: "role", Msg: "worker: --role (or WORKER_ROLE) must be events or jobs"}
}

func (r role) queues() []string {
	if r == roleEvents {
		return boot.EventQueues()
	}
	return boot.JobQueues()
}

// maxReceive is the redrive count of events.md 5.1 (3 for rules, publish and push, else 5); the job queues use 5.
func maxReceive(queue string) int {
	if slices.Contains([]string{"events-rules", "events-publish", "notify-push"}, queue) {
		return 3
	}
	return 5
}
