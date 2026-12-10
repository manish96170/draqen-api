#!/bin/sh
# Mutation check of F02-03: every guard of internal/identity/authzcache is removed in turn and the named tests must FAIL.
# Run from the repository root of a DISPOSABLE checkout (files are restored after each mutation, also on interrupt).
# Rows marked unit run `go test`; rows marked db run `go test -tags dbtest` (docker, honours DRAQEN_TEST_CONTAINER_PREFIX, needs
# DRAQEN_TEST_REQUIRE_DOCKER=1 or the suite skips). A mutation that is not killed is printed as SURVIVED and the script exits 1.
set -u
P=internal/identity/authzcache
export DRAQEN_TEST_REQUIRE_DOCKER=1
# a private directory per invocation: overlapping runs never read or delete each other's rows
W=$(mktemp -d "${TMPDIR:-/tmp}/f0203mut.XXXXXX") || exit 2
trap 'rm -rf "$W"; exit 130' INT TERM
# kind | name | file | old | new [| old2 | new2 ...] is given through the python table below
python3 - "$P" <<'PY' > "$W/rows.json"
import sys,json
P=sys.argv[1]

WS3 = [("service_loader.go","k := wsKey{ws, p.roles}","k := wsKey{ws, 0}"),("service_loader.go","l.wsC.get(wsKey{ws, p.roles}","l.wsC.get(wsKey{ws, 0}"),("service_loader.go","wsKey{ws, after.roles}","wsKey{ws, after.roles * 0}")]
def multi(rows_):
    out=[]
    for f,a,b in rows_:
        out+= ["@%s@%s"%(f,a),b]
    return out
def mut(kind,name,tests,rows_):
    f,a,b=rows_[0]
    return [kind,name,f,a,b,tests]+multi(rows_[1:])
M=[
mut("unit","workspace epoch ignored","TestWorkspaceEpochBumpReloads",WS3),
mut("unit","actor epoch ignored","TestActorKeyHasUserAndBothEpochs",[("service_actor.go","k := actorKey{ws, user, p.roles, p.subject}","k := actorKey{ws, user, 0, 0}"),("service_actor.go","l.acC.get(actorKey{ws, user, p.roles, p.subject}","l.acC.get(actorKey{ws, user, 0, 0}"),("service_actor.go","actorKey{ws, user, after.roles, after.subject}","actorKey{ws, user, after.roles * 0, after.subject * 0}")]),
mut("unit","workspace key without the tenant","TestWorkspaceKeyHasTheTenant",[("service_loader.go","k := wsKey{ws, p.roles}","k := wsKey{uuid.Nil, p.roles}"),("service_loader.go","l.wsC.get(wsKey{ws, p.roles}","l.wsC.get(wsKey{uuid.Nil, p.roles}"),("service_loader.go","wsKey{ws, after.roles}","wsKey{uuid.Nil, after.roles}")]),
mut("unit","actor key without the user","TestActorKeyHasUserAndBothEpochs",[("service_actor.go","k := actorKey{ws, user, p.roles, p.subject}","k := actorKey{ws, uuid.Nil, p.roles, p.subject}"),("service_actor.go","l.acC.get(actorKey{ws, user, p.roles, p.subject}","l.acC.get(actorKey{ws, uuid.Nil, p.roles, p.subject}"),("service_actor.go","actorKey{ws, user, after.roles, after.subject}","actorKey{ws, uuid.Nil, after.roles, after.subject}")]),
mut("unit","deny snapshots cached","TestInactiveMembersGetDenySnapshotsThatAreNotCached",[("service_actor.go",' || s.Status != "active" {',' {')]),
mut("unit","workspace status served from the cache","TestWorkspaceStatusIsReadEveryTime",[("service_loader.go","c.Status = p.wsStatus","_ = p")]),
mut("unit","user status served from the cache","TestUserStatusIsReadEveryTime",[("service_actor.go","c.UserStatus = p.userStatus","_ = p")]),
mut("unit","no singleflight","TestConcurrentColdLoadsRunOnce",[("service_flight.go","c, running := f.calls[k]","c, running := f.calls[k]\n\t\trunning = false")]),
mut("unit","follower inherits the leader's cancellation","TestFollowerSurvivesALeaderThatWasCancelled",[("service_flight.go","&& ctx.Err() == nil {","&& false {")]),
mut("unit","size bound removed","TestCacheIsBounded",[("service_cache.go","for c.ll.Len() > c.max {","for false {")]),
mut("unit","TTL above the cap accepted","TestEntriesExpireAfterTheTTL",[("types.go","c.TTL <= 0 || c.TTL > authz.MaxTTL","c.TTL <= 0")]),
mut("unit","entries never expire","TestEntriesExpireAfterTheTTL",[("service_cache.go","if !now.Before(e.exp) {","if false {")]),
mut("unit","raced build accepted","TestBumpDuringTheBuildIsRetried",[("repo_version.go","if after.roles == p.roles && after.subject == p.subject {","if true {")]),
mut("unit","endless bumps accepted","TestEndlessBumpsFailClosed",[("repo_version.go","return v, p, ErrEpochRaced","return v, p, nil")]),
mut("unit","invalidate does not fence loads in flight","TestInvalidateDropsAndDiscardsLoadsInFlight",[("service_cache.go","if gen != c.gen {\n\t\treturn 0\n\t}","")]),
mut("unit","other tenant's transaction accepted","TestWorkspaceTransactionOfAnotherTenantIsRefused",[("repo_version.go","if ti.Workspace != ws {","if false {")]),
mut("unit","writing transaction shares the cache","TestWorkspaceWritingTransactionNeverSharesTheCache",[("repo_version.go","return ti.Cacheable(), ti, nil","return true, ti, nil")]),
mut("unit","older epoch than the request's accepted","TestWorkspaceStaleEpochIsRefused",[("repo_version.go","if ti.Epochs.Roles > p.roles ||","if false && ti.Epochs.Roles > p.roles ||")]),
mut("unit","workspace snapshot handed out shared","TestWorkspaceResultIsAPrivateCopy",[("service_loader.go","c := cloneWorkspace(s)\n\tc.Status","c := s\n\tc.Status")]),
mut("unit","actor snapshot handed out shared","TestActorResultIsAPrivateCopy",[("service_actor.go","c := cloneActor(s)","c := s")]),
mut("unit","earliest expiry ignored","TestActorEntryEndsWithTheEarliestExpiry",[("service_actor.go","if e := earliest(s); !e.IsZero() && e.Before(exp) {","if e := earliest(s); false && !e.IsZero() && e.Before(exp) {")]),
mut("unit","malformed condition accepted","TestParseCond",[("repo_snapshot.go","return nil, ErrBadCondition","return nil, nil")]),
mut("unit","WithDraft changes its input","TestWithDraft",[("service_whatif.go","c := cloneWorkspace(s)","c := s")]),
mut("db","IsOwner always true","TestOwnerIsFlaggedAdminIsNot",[("repo_actorview.go","(r.system_key = 'owner')","(true)")]),
mut("db","expired assignments included","TestExpiredAssignmentsAreLeftOut",[("repo_actorview.go"," AND (a.expires_at IS NULL OR a.expires_at > $3)","")]),
mut("db","suspended member keeps its grants","TestSuspendedMemberGetsADenySnapshot",[("repo_actorview.go",'if s.Status != "active" {\n\t\ts.IsOwner = false\n\t\treturn s, nil\n\t}',"")]),
mut("db","archived groups listed","TestGroupGrantsAreIncludedArchivedGroupsAreNot",[("repo_actorview.go","AND g.archived_at IS NULL\nWHERE gm.workspace_id = $1 AND gm.user_id = $2 ORDER BY","\nWHERE gm.workspace_id = $1 AND gm.user_id = $2 ORDER BY")]),
mut("db","archived groups grant","TestGroupGrantsAreIncludedArchivedGroupsAreNot",[("repo_actorview.go","JOIN groups g ON g.workspace_id = gm.workspace_id AND g.id = gm.group_id AND g.archived_at IS NULL\n   WHERE","JOIN groups g ON g.workspace_id = gm.workspace_id AND g.id = gm.group_id\n   WHERE")]),
mut("db","group grants dropped","TestGroupGrantsAreIncludedArchivedGroupsAreNot",[("repo_actorview.go","OR (a.subject_type = 'group'","OR (false AND a.subject_type = 'group'")]),
mut("db","member type of the loader ignored","TestCeilingGroupGrantsAndExpiryThroughCan",[("repo_actorview.go","s.BaseRoleID, s.CustomerID, s.OrganizationID =",'s.MemberType = "internal"\n\ts.BaseRoleID, s.CustomerID, s.OrganizationID =')]),
mut("db","epoch ignored against the real triggers","TestEpochBumpByTriggerInvalidatesTheCache",WS3),
mut("db","member epoch ignored against the real triggers","TestMemberEpochBumpReloadsOnlyThatMember",[("service_actor.go","k := actorKey{ws, user, p.roles, p.subject}","k := actorKey{ws, user, p.roles, 0}"),("service_actor.go","l.acC.get(actorKey{ws, user, p.roles, p.subject}","l.acC.get(actorKey{ws, user, p.roles, 0}"),("service_actor.go","actorKey{ws, user, after.roles, after.subject}","actorKey{ws, user, after.roles, 0}")]),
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
