i.workspace_id = $1::uuid AND i.deleted_at IS NULL AND i.archived_at IS NULL AND /*vis*/ (FALSE) AND (((i.team_id = $2::uuid) AND (i.priority <= $3::int8)))
-- args: [00000000-0000-4000-8000-0000000000aa 00000000-0000-4000-8000-000000000201 2]
-- plan: {Constraints:[{Key:team IDs:[00000000-0000-4000-8000-000000000201]}] PinTeam:00000000-0000-4000-8000-000000000201 Risky:false ExistsCount:0}
