//go:build dbtest

package visibility

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const pgSchema = `
CREATE TABLE teams (id uuid PRIMARY KEY, workspace_id uuid NOT NULL, is_private bool NOT NULL DEFAULT false, organization_id uuid, deleted_at timestamptz);
CREATE TABLE team_members (workspace_id uuid NOT NULL, team_id uuid NOT NULL, user_id uuid NOT NULL);
CREATE TABLE issues (id uuid PRIMARY KEY, workspace_id uuid NOT NULL, team_id uuid, project_id uuid, customer_id uuid, created_by_id uuid, reporter_id uuid,
  issue_type_id uuid, status_category text, visibility text DEFAULT 'internal', security_level_id uuid, region text, deleted_at timestamptz, archived_at timestamptz,
  updated_at timestamptz DEFAULT now());
CREATE TABLE issue_assignees (workspace_id uuid NOT NULL, issue_id uuid NOT NULL, user_id uuid NOT NULL);
CREATE TABLE issue_labels (workspace_id uuid NOT NULL, issue_id uuid NOT NULL, label_id uuid NOT NULL);
CREATE TABLE comments (id uuid PRIMARY KEY, workspace_id uuid NOT NULL, issue_id uuid NOT NULL, author_type text NOT NULL DEFAULT 'user', author_id uuid, visibility text NOT NULL, deleted_at timestamptz);
CREATE TABLE issue_shares (workspace_id uuid NOT NULL, issue_id uuid NOT NULL, user_id uuid, customer_id uuid, revoked_at timestamptz, expires_at timestamptz);
CREATE INDEX ix_issues_ws_team ON issues (workspace_id, team_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX ix_ia ON issue_assignees (workspace_id, issue_id, user_id);
CREATE INDEX ix_il ON issue_labels (workspace_id, issue_id, label_id);
CREATE INDEX ix_tm ON team_members (workspace_id, team_id, user_id);
CREATE INDEX ix_is ON issue_shares (workspace_id, user_id);`

func startPG(t *testing.T) *pgx.Conn {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u11-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", "run", "-d", "--rm", "--label", "draqen-testkit-pkg=1", "--name", name, "-p", "127.0.0.1::5432", "-e", "POSTGRES_PASSWORD="+pw, "postgres:16-alpine").CombinedOutput(); err != nil {
		dockerreq.Unavailable(t, "cannot start postgres container: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		dockerreq.Unavailable(t, "no port mapping")
	}
	dsn := fmt.Sprintf("postgres://postgres:%s@%s/postgres?sslmode=disable", pw, strings.TrimSpace(strings.Split(string(out), "\n")[0]))
	var c *pgx.Conn
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		if c, err = pgx.Connect(context.Background(), dsn); err == nil {
			if _, err = c.Exec(context.Background(), "SELECT 1"); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			dockerreq.Unavailable(t, "postgres did not become ready: %v", err)
		}
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	if _, err := c.Exec(context.Background(), pgSchema); err != nil {
		t.Fatal(err)
	}
	return c
}

// pgTx makes a pgx.Tx a db.Tx so the temp-table path is taken.
type pgTx struct{ pgx.Tx }

func (pgTx) OnCommit(func(context.Context)) {}
func (t pgTx) Raw() pgx.Tx                  { return t.Tx }
