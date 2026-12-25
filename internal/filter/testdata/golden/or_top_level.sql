i.workspace_id = $1::uuid AND i.deleted_at IS NULL AND i.archived_at IS NULL AND /*vis*/ ((i.workspace_id = $2::uuid AND i.deleted_at IS NULL) AND (i.security_level_id IS NULL)) AND (((((i.estimate_points IS NULL)) OR ((i.priority = $3::int8)))))
-- args: [00000000-0000-4000-8000-0000000000aa 00000000-0000-4000-8000-0000000000aa 1]
-- plan: {Constraints:[] PinTeam:00000000-0000-0000-0000-000000000000 Risky:true ExistsCount:0}
