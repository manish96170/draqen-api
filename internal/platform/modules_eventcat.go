//go:build eventcat

package platform

import "github.com/manish96170/draqen-api/internal/platform/events"

func init() { eventCatalogue = events.EventcatCatalogue }
