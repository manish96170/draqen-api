-- Issues rows of one suite workspace (:WS:), idempotent, on top of the identity prerequisite (which creates the issue type it1 and the issues is1 and issue1; u1 is the owner, u3 an internal member, t1 the team ENG).
-- The plans of the issues tables add one new row each; the status of an issue is a plain uuid (module workflow is not built).
INSERT INTO labels (id, workspace_id, name) VALUES (md5(':WS:' || 'l1')::uuid, ':WS:', 'Frontend') ON CONFLICT DO NOTHING;
INSERT INTO components (id, workspace_id, team_id, name) VALUES (md5(':WS:' || 'c1')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, 'API') ON CONFLICT DO NOTHING;
