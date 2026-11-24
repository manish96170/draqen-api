package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const mod = "github.com/manish96170/draqen-api"

var stubs = map[string]string{
	"internal/platform/db/db.go": `package db

import "context"

type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (int, error)
	Query(ctx context.Context, sql string, args ...any) (int, error)
	QueryRow(ctx context.Context, sql string, args ...any) error
}
const Keep = 0

type Tx interface{ Querier }
type DB interface {
	WithTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
}
`,
	"internal/platform/syncid/s.go": `package syncid

import (
	"context"

	"` + mod + `/internal/platform/db"
)

const Keep = 0

func NextSyncID(ctx context.Context, tx db.Tx, n int) (int64, error) { return 0, nil }
`,
	"internal/platform/events/e.go": `package events

import (
	"context"

	"` + mod + `/internal/platform/db"
)

type Event struct{}
type Unit struct{ tx db.Tx }
type Emitter interface {
	Emit(ctx context.Context, ev Event) error
	Seal(ctx context.Context) (int64, error)
}

func (u *Unit) Emit(ctx context.Context, ev Event) error {
	_, err := u.tx.Exec(ctx, "SELECT audit.write($1)", 1)
	return err
}
`,
	"internal/other/o.go": `package other

import "context"

const Keep = 0

func NextSyncID(ctx context.Context, tx any, n int) (int64, error) { return 0, nil }
`,
}

const sealHead = `package events

import (
	"context"

	"` + mod + `/internal/platform/db"
	"` + mod + `/internal/platform/syncid"
	"` + mod + `/internal/other"
)

var _, _, _ = syncid.Keep, other.Keep, db.Keep

const auditSQL = "SELECT audit.write($1, $2)"

func (u *Unit) Seal(ctx context.Context) (int64, error) {
`

const svcHead = `package svc

import (
	"context"

	"` + mod + `/internal/platform/db"
	"` + mod + `/internal/platform/events"
	"` + mod + `/internal/platform/syncid"
)

var _, _, _ = db.Keep, events.Event{}, syncid.Keep

`

func scan(t *testing.T, files map[string]string) ([]string, error) {
	t.Helper()
	root := t.TempDir()
	all := map[string]string{}
	for k, v := range stubs {
		all[k] = v
	}
	for k, v := range files {
		all[k] = v
	}
	for rel, src := range all {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := run(root)
	var rules []string
	for _, f := range out {
		rules = append(rules, f.Rule)
	}
	sort.Strings(rules)
	return rules, err
}

type tcase struct {
	name  string
	src   string // body of Unit.Seal (sealHead) or a whole file when it starts with "package "
	extra string
	want  []string
}

func runSeal(t *testing.T, cases []tcase) {
	t.Helper()
	for _, c := range cases {
		src := c.src
		if !strings.HasPrefix(src, "package ") && !strings.HasPrefix(src, "//go:build") {
			src = sealHead + src + "\n}\n" + c.extra
		}
		got, err := scan(t, map[string]string{"internal/platform/events/seal.go": src})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
