// Package testkit provides test server, db, fakes and seed hooks (F00 2.2, section 11).
//
// Owner feature: F00. U00 delivers fakes.go (+ fakes_*.go split for the 150-line rule): in-memory fakes that satisfy every platform interface,
// each pinned by a compile-time assertion. Later units add testdb, server, actor builders and seed hooks.
package testkit
