# Paste log

Records when each fragment stops being a placeholder and becomes the only contract. Until a log file exists with a switch date for a fragment, section 4 of its owning feature doc is normative (`docs/12-api-conventions.md`, top note). The paste check (F28-U39) verifies the order below.

Order: foundation (`_base.yaml`, `common.yaml`), `developer-platform`, `webhooks-apikeys-oauth`, `issues`.

## Convention

- One file per fragment: `contract/PASTE-LOG/<fragment>.md`, where `<fragment>` is the fragment file name without `.yaml` (`foundation` covers `_base.yaml` and `common.yaml`).
- A file holds the one-row status table (owner doc, switch date, commit, paste check, drift check) and, below it, the adaptations made when the fragment was pasted.
- This README has no table: a lane adds or edits only its own fragment file, so lanes never conflict here. Add a new fragment by creating its file and, if the paste order changes, the Order line above.
- History is kept in the fragment files; do not rewrite another lane's file.
