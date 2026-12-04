#!/bin/sh
# Mutation check of F00-U20: every guard of internal/platform/settings is removed in turn and the named tests must FAIL.
# Run from the repository root of a DISPOSABLE checkout (files are restored after each mutation, also on interrupt).
# Rows marked unit run `go test`; rows marked db run `go test -tags dbtest` (docker, honours DRAQEN_TEST_CONTAINER_PREFIX, needs
# DRAQEN_TEST_REQUIRE_DOCKER=1 or the suite skips). A mutation that is not killed is printed as SURVIVED and the script exits 1.
set -u
P=internal/platform/settings
export DRAQEN_TEST_REQUIRE_DOCKER=1
# a private directory per invocation: overlapping runs never read or delete each other's rows
W=$(mktemp -d "${TMPDIR:-/tmp}/u20mut.XXXXXX") || exit 2
trap 'rm -rf "$W"; exit 130' INT TERM
# kind | name | file | old | new [| old2 | new2 ...] is given through the python table below
python3 - "$P" <<'PY' > "$W/rows.json"
import sys,json
P=sys.argv[1]
M=[
("unit","cache ignores the epoch","cache.go","e.epoch != epoch || !now.Before","!now.Before","TestCacheTTLBoundaryAndEpoch"),
("unit","cache serves one tick past the TTL","cache.go","!now.Before(e.until)","now.After(e.until)","TestCacheTTLBoundaryAndEpoch"),
("unit","cache without the fence","cache.go","if fence != c.fence {\n\t\treturn\n\t}","","TestInvalidateFencesAnInFlightLoad"),
("unit","writing tx may use the cache","resolve_load.go","if !ti.Cacheable() {","if false {","TestWritingTransactionBypassesTheCache"),
("unit","lock does not stop the walk","resolve_walk.go","if res.LockedAt != nil {\n\t\t\tbreak\n\t\t}","","TestResolveLockStopsTheWalk"),
("unit","lock of a non-lockable key counts","resolve_walk.go","r.locked && def.Lockable","r.locked","TestResolveNonLockableIgnoresLock"),
("unit","instance cap not applied","resolve_walk.go","res.Value, _ = c.clamp(res.Value)","_ = c","TestResolveClampsToInstanceMax"),
("unit","sub-team inheritance toggle ignored","resolve_walk.go","i >= 0 && e.toggle(m, def.InheritGroup, cur);","i >= 0 && (e.toggle(m, def.InheritGroup, cur) || true);","TestResolveSubTeamInheritance"),
("unit","key without inherit_group inherits","resolve_walk.go","if def.InheritGroup == \"\" || e.teams == nil {","if e.teams == nil {","TestResolveSubTeamInheritance"),
("unit","workspace key missing from the load","resolve_load.go","WHERE workspace_id = $1 AND scope_type <> 'user'","WHERE scope_type <> 'user'","TestEveryLoadNamesTheWorkspace"),
("unit","foreign workspace accepted","resolve.go","case ws == uuid.Nil || ti.Workspace != ws:","case ws == uuid.Nil:","TestResolveFailsClosedOutsideTheTransaction"),
("unit","no transaction accepted","resolve.go","case !ok:\n\t\treturn ti, ErrNoTxContext","case !ok:\n\t\treturn ti, nil","TestResolveFailsClosedOutsideTheTransaction"),
("unit","TTL above 60 s accepted","resolve.go","ttl < 0 || ttl > MaxTTL","ttl < 0","TestTTLIsCappedAt60Seconds"),
("unit","local epoch bumps before commit","cache.go","tx.OnCommit(func(context.Context) {\n\t\tl.mu.Lock()\n\t\tl.m[ws]++\n\t\tl.mu.Unlock()\n\t})","l.mu.Lock()\n\tl.m[ws]++\n\tl.mu.Unlock()","TestLocalEpochBumpIsUndoneByRollback"),
("unit","deferred scopes accepted","scope.go","func scopeSupported(scope string) bool { return scope == ScopeWorkspace }","func scopeSupported(scope string) bool { return true }","TestSetRefusesDeferredScopes"),
("unit","trigger refusal not mapped","scope.go","pg.Code == \"0A000\" {","pg.Code == \"XXXXX\" {","TestMapWriteTurnsTheTriggerRefusalIntoTheDeferredError"),
("unit","scope not checked against def.scopes","scope.go","if !in(s.Scope, def.Scopes) {","if false {","TestSetRefusesBadTargetsAndKeys"),
("unit","workspace scope may name another workspace","scope.go","s.Scope == ScopeWorkspace && s.ID != ws","false","TestSetRefusesBadTargetsAndKeys"),
("unit","plan gate skipped","set.go","if def.FeatureKey != \"\" {","if false {","TestPlanGateThroughFeatureKey"),
("unit","schema not validated","set_validate.go","if err := schemaOK(sch, v); err != nil {","if err := schemaOK(sch, v); err != nil && false {","TestValidateValue"),
("unit","type class not checked","set_validate.go","if !typeClassOK(def.ValueType, v) {","if false {","TestValidateValue"),
("unit","instance_max not enforced on write","set_validate.go","if _, ok := c.clamp(v); !ok {","if _, ok := c.clamp(v); !ok && false {","TestValidateValue"),
("unit","DeleteScope accepts the workspace scope","scope.go","scopeType == ScopeWorkspace || ","","TestDeleteScopeRefusesWorkspaceAndNil"),
("unit","Get ignores the Go type","typed.go","!fits(t, d.ValueType)","false","TestCheckType"),
("unit","duplicate keys across modules","load.go","if prev, dup := where[e.Key]; dup {","if prev, dup := where[e.Key]; dup && false {","TestLoadMergesModulesAndRefusesDuplicates","@registry.go@if _, dup := r.defs[d.Key]; dup {","if _, dup := r.defs[d.Key]; dup && false {"),
("unit","default not validated against its schema","registry.go","if err := schemaOK(sch, d.Default); err != nil {","if err := schemaOK(sch, d.Default); err != nil && false {","TestLoadRefusesInvalidEntries"),
("unit","unknown fields accepted","load.go","dec.DisallowUnknownFields()\n\tvar es []entry","var es []entry","TestLoadRefusesInvalidEntries"),
("unit","registry hands out its own Def","registry.go","return cloneDef(d), true","return d, true","TestRegistryReturnsCopies"),
("unit","sync of an empty registry","registry_sync.go","if len(reg.All()) == 0 {","if false {","TestSyncRefusesEmptyRegistry"),
("db","sync without the privilege check","registry_sync.go","if !ok {\n\t\treturn res, ErrRegistryWriteDenied\n\t}","","TestSyncFailsClosedWithoutTheGrant","func denied(err error) error {","func denied(err error) error {\n\tif err != nil {\n\t\treturn err\n\t}"),
("db","sync never revives a returning key","registry_sync.go","since_version = EXCLUDED.since_version, deprecated_at = NULL","since_version = EXCLUDED.since_version","TestSyncInsertsUpdatesAndDeprecates"),
("db","sync rewrites unchanged rows","registry_sync.go","WHERE (t.category,","WHERE true OR (t.category,","TestSyncIsIdempotent"),
("db","same value written twice emits twice","set.go","if bytes.Equal(canon(cur.value), canon(value)) {","if bytes.Equal(canon(cur.value), canon(value)) && false {","TestSetResolveResetRoundTrip"),
("db","sensitive keys leak values","set_event.go","if def.Sensitive {\n\t\tp[\"changed\"] = true","if false {\n\t\tp[\"changed\"] = true","TestSensitiveKeyEventCarriesNoValues"),
("db","lock is not idempotent","lock.go","case cur != nil && cur.locked == locked, cur == nil && !locked:","case cur == nil && !locked:","TestLockUnlockEventsAndResolution"),
("db","reset of a locked row allowed","set.go","if cur.locked {\n\t\treturn lockedErr(s)\n\t}","","TestLockUnlockEventsAndResolution"),
("db","non-lockable keys can be locked","lock.go","if !def.Lockable {\n\t\treturn fieldErr","if false {\n\t\treturn fieldErr","TestLockRefusals"),
("db","rows are not locked FOR UPDATE","set.go","AND key = $4 FOR UPDATE`","AND key = $4`","TestConcurrentWritersAndLockers"),
("db","DeleteScope keeps the cache","scope.go","\treturn e.changed(ctx, tx, ws)\n}\n\n// changed","\treturn nil\n}\n\n// changed","TestDeleteScopeDropsRowsAndCache"),
("db","neither epoch bump nor invalidation (each alone is redundant, both guard the writer's own cache)","scope.go","tx.OnCommit(func(context.Context) { e.cache.invalidate(ws) })","","TestCacheCoherenceAcrossInstances","if err := e.bump(ctx, tx, ws); err != nil {","if err := error(nil); err != nil {"),
("db","event carries a wrong new value","set.go","if err := e.emitUpdated(ctx, tx, ws, def, s, id, ver, old, value); err != nil {","if err := e.emitUpdated(ctx, tx, ws, def, s, id, ver, old, nil); err != nil {","TestSetResolveResetRoundTrip"),
("unit","numbers decoded through float64","registry_schema.go","dec.UseNumber()\n\tvar v any","var v any","TestCanonKeepsNumbersBeyondFloat64Distinct"),
("unit","instance cap max not enforced","registry_schema.go","case c.Max != nil && r.Cmp(c.Max) > 0:","case c.Max != nil && r.Cmp(c.Max) > 0 && false:","TestInstanceCapAndIntegerClassAreExact"),
("unit","TTL counted from the end of the load","resolve_load.go","until := began.Add(e.ttl)","until := e.clk.Now().Add(e.ttl + began.Sub(began))","TestExpiryStartsAtTheSnapshot"),
("unit","loads not coalesced","cache_flight.go","if f, ok := c.flights[k]; ok {","if f, ok := c.flights[k]; ok && false {","TestConcurrentMissesShareOneLoad"),
("unit","a flight is joined across Invalidate","resolve_load.go","flightKey{ws, ep, fence}","flightKey{ws, ep, 0}","TestFlightsRespectInvalidationAndCancellation"),
("db","savepoint rollback still commits","set_guard.go","return l.verify(ctx, tx) })","return nil })","TestSavepointRollbackOfASettingsWriteRefusesTheCommit"),
("db","repeated staged version not detected","set_guard.go","w.version <= prev.version || !prev.exists","w.version < 0 && prev.version < 0","TestSavepointRollbackThenDifferentRewriteRefusesTheCommit"),
("db","exact JSON comparison lost","set.go","v, err := decodeExact(raw)","var v any\n\terr := json.Unmarshal(raw, &v)","TestAdjacentLargeIntegersAreTwoWrites"),

("unit","number bounds removed","registry_numbers.go","return len(text) <= maxExpText && err == nil && e >= -maxExponent && e <= maxExponent","return len(text) <= maxExpText && err == nil && e >= -maxExponent && e <= maxExponent || true","TestExtremeNumbersInAJSONValueAreRefused"),
("unit","bounded numbers not checked before the schema","registry_schema.go","if v, err := decodeExact(raw); err != nil || !boundedNumbers(v) {","if v, err := decodeExact(raw); err != nil || !boundedNumbers(v) && false {","TestExtremeNumbersInAJSONValueAreRefused"),
("unit","an older snapshot is shareable","resolve_load.go","m.shareable = rc","m.shareable = rc || true","TestOlderSnapshotIsNeverShared"),
("db","an older snapshot poisons the cache","resolve_load.go","m.shareable = rc","m.shareable = rc || true","TestOldSnapshotDoesNotPoisonTheCache"),
("db","SyncAs without the privilege check or mapping","registry_sync.go","if !ok {\n\t\treturn res, ErrRegistryWriteDenied\n\t}","","TestSyncFailsClosedWithoutTheGrant","func denied(err error) error {","func denied(err error) error {\n\tif err != nil {\n\t\treturn err\n\t}"),
("unit","plain numbers unbounded","registry_numbers.go","return len(text) <= maxPlainText","return true","TestNumberDomainIsClosedUnderJSONBExpansion"),
("unit","exponent forms capped below the expanded size","registry_numbers.go","return len(text) <= maxPlainText","return len(text) <= 300","TestNumberDomainIsClosedUnderJSONBExpansion"),
("db","stored form is not accepted again","registry_numbers.go","return len(text) <= maxPlainText","return len(text) <= 300","TestAcceptedNumbersRoundTripThroughJSONB"),
]
print(json.dumps(M))
PY
python3 -u - "$P" "$W/rows.json" <<'PY'
import json,sys,subprocess,os,shutil
P=sys.argv[1]
M=json.load(open(sys.argv[2]))
killed=0; surv=[]
for row in M:
    kind,name,f,old,new,tests=row[:6]
    extra=row[6:]
    pairs=[(old,new)]+[(extra[i],extra[i+1]) for i in range(0,len(extra),2)]
    files={}  # a pattern written "@file.go@text" edits another file of the same mutation
    for a,_ in pairs:
        fn=a[1:a.index("@",1)] if a.startswith("@") else f
        files.setdefault(f"{P}/{fn}",None)
    for p in files: shutil.copy(p,p+".orig")
    try:
        ok=True
        for a,b in pairs:
            fn,a=(a[1:a.index("@",1)],a[a.index("@",1)+1:]) if a.startswith("@") else (f,a)
            p=f"{P}/{fn}"
            s=open(p).read()
            if a not in s:
                print(f"BROKEN   {name}: pattern not found in {fn}"); surv.append(name+" (pattern)"); ok=False; break
            open(p,"w").write(s.replace(a,b,1))
        if ok:
            cmd=["go","test","-count=1","-run",tests+"$"] + (["-tags","dbtest"] if kind=="db" else []) + ["./"+P+"/"]
            r=subprocess.run(cmd,capture_output=True,text=True)
            out=r.stdout+r.stderr
            if r.returncode!=0 and "panic:" in out:
                print(f"BROKEN   {name}: the test crashed instead of failing an assertion"); surv.append(name+" (panic)")
            elif r.returncode!=0 and "[build failed]" not in out and "--- FAIL: "+tests in out:
                killed+=1; print(f"KILLED   {name}  ({tests})")
            elif r.returncode!=0 and "[build failed]" in out:
                print(f"BROKEN   {name}: mutation does not compile"); surv.append(name+" (build)")
            else:
                print(f"SURVIVED {name}  ({tests})"); surv.append(name)
    finally:
        for p in files: shutil.move(p+".orig",p)
print(f"mutations: {len(M)}, killed: {killed}, survived or broken: {len(surv)}")
for s in surv: print("  -",s)
sys.exit(1 if surv else 0)
PY
rc=$?
rm -rf "$W"
exit $rc
