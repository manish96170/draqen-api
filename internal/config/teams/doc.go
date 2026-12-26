// Package teams is the teams service core of module config (F03-09): team create and update, key rules, key aliases, the team_closure table and the
// Teams.LockKey provider used by the issue-create transaction of F04.
//
// Lock order (DEC-2): team_counters (step 3) comes before every other domain row (step 5), and the teams row is a domain row. A key change locks the
// teams row FOR UPDATE and never touches team_counters, so it can wait for an issue-create transaction but never holds something that transaction waits
// for. Implicit locks: inserting a team_counters, team_key_aliases or team_closure row takes FOR KEY SHARE on the teams row (foreign key check), which
// conflicts only with FOR UPDATE (a key change, a delete) and not with the FOR NO KEY UPDATE of LockKey. A key change also fires the trg_team_key_retire
// trigger, which writes team_key_aliases rows of the same team inside the same statement.
//
// Held by the owner (QB-4) and therefore refused, never settled here: reassigning an old key, a team re-taking its own retired key, and a key whose reserved
// row survived a purge. Every such collision answers ErrKeyTaken.
package teams
