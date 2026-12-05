// Package boot is the start-up code the four binaries share (F00-U24): inputs read from the process, the Plan that wraps SSM once and
// fails fast on a missing port, the platform routes, the Lambda Runtime API loop and the shutdown flush.
//
// It holds no package state. events.Configure and obs.Configure write package variables of other packages and tenantctxlint allows that
// from main and init only, so each main calls them itself with what Plan returns.
package boot
