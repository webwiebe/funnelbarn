package mcp

import (
	"context"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

// registerRecordingTools registers the read-only recording_stats tool. It
// answers one question: do recordings arrive for a project, and when did the
// newest one start. It returns counts and times only, never session content.
func registerRecordingTools(s *mcp.Server, d *Deps) {
	addTool(s, d, &mcp.Tool{
		Name: "recording_stats",
		Description: "Count the session recordings a project has stored over a time range, per " +
			"environment, with the start time of the newest one and how many are playable " +
			"(hold the full snapshot). Use it to confirm that recordings arrive. Defaults to " +
			"the last 7 days; pass `environment` to restrict to one recorded environment, or " +
			"`group_by_host` to split each environment by the host of the page the recording " +
			"started on. Returns counts and timestamps only, no session content.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(false)},
	}, scopeRead, recordingStats)
}

type recordingStatsIn struct {
	Project     string `json:"project,omitempty" jsonschema:"Project slug or ID; defaults to the repository's project from the x-funnelbarn-project header."`
	From        string `json:"from,omitempty" jsonschema:"Start of the range, RFC 3339 or YYYY-MM-DD. Defaults to 7 days before to."`
	To          string `json:"to,omitempty" jsonschema:"End of the range, RFC 3339 or YYYY-MM-DD. Defaults to now."`
	Environment string `json:"environment,omitempty" jsonschema:"Restrict to one recorded environment (see list_environments); omit for every environment."`
	GroupByHost bool   `json:"group_by_host,omitempty" jsonschema:"Split each environment by the host of the recording's page URL."`
}

type recordingStatsOut struct {
	Project         string                  `json:"project" jsonschema:"Slug of the project these counts are for."`
	From            time.Time               `json:"from" jsonschema:"Start of the range (inclusive)."`
	To              time.Time               `json:"to" jsonschema:"End of the range (inclusive)."`
	Environment     string                  `json:"environment,omitempty" jsonschema:"The environment filter applied, empty if none."`
	Total           int64                   `json:"total" jsonschema:"Recordings started in range, across every group."`
	NewestStartedAt *time.Time              `json:"newest_started_at,omitempty" jsonschema:"Start time of the newest recording in range; absent when there is none."`
	Groups          []domain.RecordingCount `json:"groups" jsonschema:"One entry per environment, or per environment and host with group_by_host. Recordings stored before FR-019 have an empty environment."`
}

func recordingStats(ctx context.Context, c *Call, in recordingStatsIn) (recordingStatsOut, error) {
	if c.Deps.Recordings == nil {
		return recordingStatsOut{}, errors.New("recording stats are not configured on this server")
	}
	p, err := c.Project(ctx, in.Project)
	if err != nil {
		return recordingStatsOut{}, err
	}
	from, to, err := parseRange(in.From, in.To, time.Now())
	if err != nil {
		return recordingStatsOut{}, err
	}
	groups, err := c.Deps.Recordings.RecordingCounts(ctx, p.ID, domain.RecordingCountOpts{
		Environment: in.Environment, From: from, To: to, ByHost: in.GroupByHost,
	})
	if err != nil {
		return recordingStatsOut{}, err
	}
	out := recordingStatsOut{Project: p.Slug, From: from, To: to, Environment: in.Environment, Groups: nonNil(groups)}
	for _, g := range groups {
		out.Total += g.Recordings
		if out.NewestStartedAt == nil || g.NewestStartedAt.After(*out.NewestStartedAt) {
			t := g.NewestStartedAt
			out.NewestStartedAt = &t
		}
	}
	return out, nil
}
