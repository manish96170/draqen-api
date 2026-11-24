// Package lockorder holds the lock-order concurrency suite of F00-U63 (owner: F00 platform kit). The tests (build tag dbtest) run pairs of the six
// transaction shapes of DEC-2 against a real Postgres as draqen_app under lock_timeout = 2s and prove there is no deadlock and no lock timeout.
package lockorder
