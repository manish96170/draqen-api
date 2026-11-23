package svc

import "context"

var currentWorkspace string

var sessions = map[string]string{}

func Remember(ctx context.Context, k, v string) { sessions[k] = v }

func init() { sessions[currentWorkspace] = "x" }

func Branch(tier string) bool { return tier == "dedicated" }
