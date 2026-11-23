// Package apperr is the error model: typed codes mapped to application/problem+json (F00 2.2, 12-api-conventions section 7).
//
// Owner feature: F00. Implemented by U02. The Code is an open string: clients tolerate unknown codes.
// Stack traces and SQL never leave the process; 500 messages are generic and carry only request_id.
// entitlement_required (conventions X5, still open in the docs): 403 by default (EntitlementStatusDefault); 402 only when instance config
// api.entitlement_status says so (F19 billing prompt), injected as Policy.EntitlementStatus into Policy.Render (no global state). The wire code and extensions.feature never change; clients key on the code, not the status.
// Frozen by U00: signatures only. Code constants carry the prefix Code (see PR note: name clash with constructors).
package apperr
