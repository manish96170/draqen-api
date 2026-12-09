package audit

// The one statement of the payload writer: the thirteen-argument audit.write (migration 810, SECURITY DEFINER), which inserts the audit row and its
// audit_payloads row in the caller's transaction. The workspace is the transaction's GUC, never an argument. This is the only non-test file of the
// package that names audit.write (a test checks); the sealer files stay free of it.
const qWritePayload = `SELECT r_id, r_inserted FROM audit.write($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10::text::inet, $11, $12::jsonb, $13::jsonb)`
