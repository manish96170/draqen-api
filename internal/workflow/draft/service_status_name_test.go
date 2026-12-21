package draft

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestStatusUpdateRenameToUsedNameIsRejected(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	d := Doc{Statuses: []Status{
		{ID: a, NameI18n: map[string]string{"en": "Open"}, Category: "unstarted", Color: "#000000", SortKey: "a"},
		{ID: b, NameI18n: map[string]string{"en": "Done"}, Category: "completed", Color: "#000000", SortKey: "b"},
	}}
	args, _ := json.Marshal(map[string]any{"id": b, "name_i18n": map[string]string{"en": "open"}})
	err := d.statusUpdate(args)
	var oe *OpError
	if !errors.As(err, &oe) || oe.Code != CodeNameInUse {
		t.Fatalf("want %s, got %v", CodeNameInUse, err)
	}
	same, _ := json.Marshal(map[string]any{"id": b, "name_i18n": map[string]string{"en": "DONE"}})
	if err := d.statusUpdate(same); err != nil {
		t.Fatalf("keeping the own name is fine: %v", err)
	}
}
