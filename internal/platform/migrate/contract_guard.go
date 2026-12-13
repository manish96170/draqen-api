package migrate

import (
	"context"
	"errors"
)

// Codes of the contract guard. A refusal is a fixed word: it never carries SQL, a file body or a value read from the database.
const (
	CodeContractBlocked  = "contract_blocked"
	GateReleaseUnknown   = "release_unknown"
	GateReleaseInvalid   = "min_compatible_release_invalid"
	GateExpandNotApplied = "expand_not_applied"
	GateExpandTooRecent  = "expand_release_not_older"
)

// ContractFile is the verdict on one pending contract file.
type ContractFile struct {
	Module  string `json:"module"`
	Version int64  `json:"version"`
	Name    string `json:"name"`
	Allowed bool   `json:"allowed"`
	Code    string `json:"code,omitempty"`
}

// ContractReport is the answer of `check-contract`: may the pending contract files of this release run now.
type ContractReport struct {
	Release       string         `json:"release"`
	MinCompatible string         `json:"min_compatible_release,omitempty"`
	Allowed       bool           `json:"allowed"`
	Code          string         `json:"code,omitempty"`
	Files         []ContractFile `json:"files"`
}

// CheckContract is the contract guard (F27 9.3, F00 RULE-21). It plans a run with contract files and applies the gate of CheckGate to every pending
// contract file, without taking the lock and without applying anything. A file is allowed only when every expand file it depends on is applied (so a
// pending expand file blocks it) and was introduced by a release strictly older than min_compatible_release of the target release, the row of
// platform.app_releases that the app deploy writes once the previous release no longer runs. The guard reads the ledger, the files and that row only:
// listing the live Lambda versions of F27 9.3 is not done here (open question in the unit notes). A refusal is a report, not an error; an error is a
// failure to decide (database, checksum, dirty record, a file that depends on nothing).
func (r *Runner) CheckContract(ctx context.Context) (ContractReport, error) {
	rep := ContractReport{Release: r.opt.Release, Allowed: true, Files: []ContractFile{}}
	if err := r.st.Bootstrap(ctx); err != nil {
		return rep, err
	}
	applied, err := r.st.Applied(ctx)
	if err != nil {
		return rep, err
	}
	plan, err := BuildPlan(r.mods, r.files, applied, true)
	if err != nil {
		return rep, err
	}
	var pending []File
	for _, f := range plan {
		if f.Phase == Contract {
			pending = append(pending, f)
		}
	}
	if len(pending) == 0 {
		return rep, nil
	}
	min, err := r.st.MinCompatible(ctx, r.opt.Release)
	unknown := errors.Is(err, ErrUnknownRelease)
	if err != nil && !unknown {
		return rep, err
	}
	rep.MinCompatible = min
	for _, f := range pending {
		cf := ContractFile{Module: f.Module, Version: f.Version, Name: f.Name, Allowed: true}
		if unknown {
			cf.Allowed, cf.Code = false, GateReleaseUnknown
		} else if code, gerr := gateCheck(f, applied, min); gerr != nil {
			cf.Allowed, cf.Code = false, code
		}
		if !cf.Allowed {
			rep.Allowed, rep.Code = false, CodeContractBlocked
		}
		rep.Files = append(rep.Files, cf)
	}
	return rep, nil
}
