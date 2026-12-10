//go:build dbtest

package roles

// u108Columns: the columns of the 14 tables of F00-U108, sorted, as data-model 06 sections 3 and 5 define them (plus the surrogate ids named in the migrations).
var u108Columns = map[string]string{
	"gate_types":                 "applicable_on,is_builtin,key,message_key,params_schema,requires_entitlement,schema_version",
	"integration_event_receipts": "created_at,error,event_type,id,integration_id,payload_sha256,provider_delivery_id,status,workspace_id",
	"integrations":               "auth_method,base_url,config,config_dek_wrapped,config_enc,config_enc_version,config_kek_id,connected_by_id,created_at,custom_ca_pem,deleted_at,error_count_24h,external_account_id,external_account_name,id,last_checked_at,last_error_at,last_event_at,name,next_check_at,scope_type,secret_expires_at,status,status_detail,team_id,type,updated_at,variant,version,workspace_id",
	"rule_chain_visits":          "chain_id,created_at,depth,id,rule_id,workspace_id",
	"rule_delays":                "cancel_reason,chain_depth,chain_id,claimed_by,claimed_until,context,created_at,external_schedule_id,fired_at,id,recheck,resume_at,resume_path,rule_id,rule_version_no,run_created_at,run_id,state,step_id,subject_id,subject_type,trigger_event_id,updated_at,workspace_id",
	"rule_references":            "id,path,ref_id,ref_type,rule_id,workspace_id",
	"rule_run_actions":           "action_type,after,before,created_at,duration_ms,error_code,error_message,id,result,run_id,seq,status,step_id,target_id,target_type,workspace_id",
	"rule_runs":                  "actor_id,actor_type,caused_by_actor_id,caused_by_actor_type,chain_depth,chain_id,conditions_trace,config_version_id,counted_toward_quota,created_at,duration_ms,error_code,error_message,finished_at,id,is_dry_run,parent_run_id,rule_id,rule_version_no,run_as_type,skip_reason,status,subject_id,subject_type,trigger_event_id,trigger_type,workspace_id",
	"rule_schedules":             "claimed_by,claimed_until,cron,id,interval_s,kind,last_tick_at,next_fire_at,relative,rule_id,timezone,workspace_id",
	"rule_scope_items":           "id,rule_id,scope_id,scope_type,workspace_id",
	"rule_stats_daily":           "actions,blocked,day,errors,id,rule_id,runs,total_ms,workspace_id",
	"rule_templates":             "category,definition,description_i18n,key,min_plan,name_i18n,params_schema,position",
	"rules":                      "action_count,allow_rule_origin_events,auto_disable_after,config_version_id,consecutive_failures,created_at,created_by_id,created_by_type,debug_until,definition,definition_hash,definition_schema,deleted_at,description,has_draft,id,is_enabled,is_template,kind,last_run_at,last_run_status,managed_by_id,managed_by_type,max_chain_depth,name,owner_id,owner_lost_at,pause_reason,paused_at,published_version_no,run_as_role_id,run_as_type,sort_key,step_count,stop_processing,template_key,trigger_type,updated_at,version,workspace_id",
	"user_integration_accounts":  "created_at,external_handle,external_user_id,id,integration_id,linked_at,scopes,status,token_dek_wrapped,token_enc,token_kek_id,updated_at,user_id,workspace_id",
}
