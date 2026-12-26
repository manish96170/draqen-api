i.workspace_id = $1::uuid AND i.deleted_at IS NULL AND i.archived_at IS NULL AND /*vis*/ ((i.workspace_id = $2::uuid AND i.deleted_at IS NULL) AND (i.team_id = ANY($3::uuid[]) AND i.security_level_id IS NULL)) AND (((i.priority = $4::int8)))
-- args: [00000000-0000-4000-8000-0000000000aa 00000000-0000-4000-8000-0000000000aa [00000000-0000-4000-8000-000000000201 00000000-0000-4000-8000-000000000202] 1]
-- plan: {Constraints:[] PinTeam:00000000-0000-0000-0000-000000000000 Risky:false ExistsCount:0}
