//go:build dbtest

package publish_test

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

type publishPage = publish.VersionPage

func publishSubject(wf uuid.UUID) config.Subject { return publish.Subject(wf) }

func publishPg() publish.PgStore { return publish.PgStore{} }
