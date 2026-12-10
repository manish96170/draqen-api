// Command mockserver serves the examples of the contract fragments (testing-strategy section 2, F00-U28). It is a development and UI
// test aid: no auth, no state, no network beyond the listen address, loopback by default.
//
//	go run ./internal/platform/testkit/mockserver -contract contract -addr 127.0.0.1:4010
//
// `Prefer: code=NNN` selects a declared status; an operation without an example answers 501 (problem+json), it is never invented.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"
)

func main() {
	dir := flag.String("contract", "contract", "directory of the contract fragments")
	addr := flag.String("addr", "127.0.0.1:4010", "listen address")
	flag.Parse()
	h, err := New(*dir)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: *addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("mockserver: %d operations on http://%s", len(h.routes), *addr)
	log.Fatal(srv.ListenAndServe())
}
