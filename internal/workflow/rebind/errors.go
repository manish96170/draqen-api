package rebind

import "errors"

var (
	// ErrBadDeps: a constructor was given a nil required port.
	ErrBadDeps = errors.New("rebind: missing required dependency")
	// ErrBadPayload: the job payload is not a rebind payload; retrying cannot help.
	ErrBadPayload = errors.New("rebind: invalid job payload")
	// ErrUnmappedStatus: an issue sits in a status the mapping does not cover; the job stops instead of guessing a target.
	ErrUnmappedStatus = errors.New("rebind: an issue is in a status without a mapping")
	// ErrBindingChanged: the binding no longer points at the workflow the job started from.
	ErrBindingChanged = errors.New("rebind: the binding changed while the job ran")
	// ErrShortMove: the mover moved fewer issues than asked.
	ErrShortMove = errors.New("rebind: the mover did not move every issue of the batch")
	// ErrWorkflowNotFound: a workflow has no live statuses or does not exist.
	ErrWorkflowNotFound = errors.New("rebind: workflow not found")
	// ErrNoWorkspace: neither the transaction nor the actor names a workspace.
	ErrNoWorkspace = errors.New("rebind: no workspace in the context")
)
