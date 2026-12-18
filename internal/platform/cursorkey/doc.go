// Package cursorkey holds the stable server key behind sealed list cursors (F00 8.5, F07 RULE-13) and derives one key per purpose from it.
//
// Owner feature: F00 (uncounted unit F00-cursor-key, decision B65-CURSOR1). The root key is read once at start-up from the secret store
// port by bootstrap, never from config or code. Each list derives its own key with HKDF (DeriveKey), so a cursor of one list never verifies
// on another. A sealed cursor carries the id of the root key that signed it, so the root key can rotate: the ring signs with the current
// key and verifies against the current and the previous ones.
// Secrets rule: no error, String, GoString or format verb here contains a root key, a derived key or a MAC.
package cursorkey
