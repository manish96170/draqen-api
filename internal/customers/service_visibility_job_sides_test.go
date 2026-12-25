package customers

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestVisibilityJobPassesPreviousAsFromAndCurrentAsTo(t *testing.T) {
	cid, oldL, newL := uuid.New(), uuid.New(), uuid.New()
	oldF, newF := `{"schema_version":1,"filter":{"priority":{"eq":1}}}`, `{"schema_version":1,"filter":{"priority":{"eq":2}}}`
	st := &jobStore{cur: Customer{ID: cid, HideLabelID: &newL, VisibilityFilter: json.RawMessage(newF)}, rows: jobRows(1, func(int) bool { return true }), restricted: 3}
	f, skipped := &fakeCompiler{}, -1
	j := VisibilityJob{Store: st, Compiler: f, ReportRestricted: func(n int) { skipped = n }}
	if err, _, _ := runJob(t, j, VisibilityPayload{CustomerID: cid, Previous: VisibilitySettings{HideLabelID: &oldL, Filter: json.RawMessage(oldF)}}); err != nil {
		t.Fatal(err)
	}
	from, to := st.sides[0], st.sides[1]
	if *from.HideLabel != oldL || *to.HideLabel != newL || from.Filter.(tagFrag) != tagFrag(oldF) || to.Filter.(tagFrag) != tagFrag(newF) {
		t.Fatalf("sides swapped or wrong: %+v %+v", from, to)
	}
	if skipped != 3 {
		t.Fatalf("restricted %d", skipped)
	}
}
