-- +goose Up
-- The agent reports read every agent event in a 90 day lookback. Through
-- idx_events_project_occurred that was one table lookup per event of the
-- project, scattered over the whole table: about 120 MB and 14 s on a cold
-- cache (#630). This index holds every column the read needs, and only the
-- names it asks for. The name list must equal agentEventNames in
-- internal/features/agents/model.go; query_plan_test.go checks that.
CREATE INDEX IF NOT EXISTS idx_events_agent_report
    ON events (project_id, occurred_at, name, session_id, user_id_hash, properties)
    WHERE name IN ('issue_opened','issue_refined','needs_you_raised','needs_you_answered','pr_opened','pr_merged','ci_result','deployment_status','workflow_completed','commit_made','prod_deploy_started');

-- +goose Down
DROP INDEX IF EXISTS idx_events_agent_report;
