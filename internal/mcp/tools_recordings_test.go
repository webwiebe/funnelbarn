package mcp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
)

func seedRecording(t *testing.T, env *testEnv, id, projectID, environment, pageURL string, snapshot bool, startedAt time.Time) {
	t.Helper()
	err := env.Store.UpsertRecording(context.Background(), domain.Recording{
		ID: id, ProjectID: projectID, SessionID: "s-" + id, Environment: environment,
		HasSnapshot: snapshot, StartedAt: startedAt, PageURL: pageURL,
	})
	if err != nil {
		t.Fatalf("UpsertRecording(%s): %v", id, err)
	}
}

func TestRecordingStatsTool_CountsPerEnvironmentAndHost(t *testing.T) {
	env := newTestEnv(t, nil)
	a := env.createProject(t, "Alpha", "alpha")
	b := env.createProject(t, "Beta", "beta")
	now := time.Now().UTC().Truncate(time.Second)
	newest := now.Add(-time.Hour)

	seedRecording(t, env, "r1", a.ID, "production", "https://bugbarn.wiebe.xyz/issues", true, now.Add(-3*time.Hour))
	seedRecording(t, env, "r2", a.ID, "production", "https://bugbarn.wiebe.xyz/", false, newest)
	seedRecording(t, env, "r3", a.ID, "production", "https://www.example.com/pricing", true, now.Add(-2*time.Hour))
	seedRecording(t, env, "r4", a.ID, "staging", "https://stg.example.com", true, now.Add(-30*time.Minute))
	seedRecording(t, env, "r5", a.ID, "production", "https://bugbarn.wiebe.xyz/old", true, now.AddDate(0, 0, -30))
	seedRecording(t, env, "r6", b.ID, "production", "https://other.example.com/", true, now)

	cs := env.connect(t, tokenRead, a.Slug)

	var out recordingStatsOut
	callOK(t, cs, "recording_stats", nil, &out)
	if out.Project != a.Slug || out.Total != 4 {
		t.Fatalf("project=%q total=%d, want alpha and 4 (project B and the 30 day old row excluded)", out.Project, out.Total)
	}
	if len(out.Groups) != 2 || out.Groups[0].Environment != "production" || out.Groups[0].Recordings != 3 || out.Groups[0].Playable != 2 {
		t.Errorf("groups = %+v, want production 3 recordings 2 playable, then staging", out.Groups)
	}
	if out.NewestStartedAt == nil || !out.NewestStartedAt.Equal(now.Add(-30*time.Minute)) {
		t.Errorf("newest_started_at = %v, want %v", out.NewestStartedAt, now.Add(-30*time.Minute))
	}
	if !out.Groups[0].NewestStartedAt.Equal(newest) {
		t.Errorf("production newest = %v, want %v", out.Groups[0].NewestStartedAt, newest)
	}

	callOK(t, cs, "recording_stats", map[string]any{"environment": "production", "group_by_host": true}, &out)
	if len(out.Groups) != 2 || out.Total != 3 {
		t.Fatalf("by host: groups=%+v total=%d, want 2 hosts and 3 recordings", out.Groups, out.Total)
	}
	if g := out.Groups[0]; g.Host != "bugbarn.wiebe.xyz" || g.Recordings != 2 {
		t.Errorf("first host group = %+v, want bugbarn.wiebe.xyz with 2", g)
	}
	if g := out.Groups[1]; g.Host != "www.example.com" || g.Recordings != 1 {
		t.Errorf("second host group = %+v, want www.example.com with 1", g)
	}
}

func TestRecordingStatsTool_EmptyRangeAndListedReadOnly(t *testing.T) {
	env := newTestEnv(t, nil)
	a := env.createProject(t, "Alpha", "alpha")
	cs := env.connect(t, tokenRead, a.Slug)

	var out recordingStatsOut
	callOK(t, cs, "recording_stats", nil, &out)
	if out.Total != 0 || out.NewestStartedAt != nil || out.Groups == nil || len(out.Groups) != 0 {
		t.Errorf("empty project: %+v, want zero total, no newest, empty non-nil groups", out)
	}
	if msg := callErr(t, cs, "recording_stats", map[string]any{"from": "2026-01-10", "to": "2026-01-01"}); msg == "" {
		t.Error("want an error for from after to")
	}

	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range res.Tools {
		if tool.Name == "recording_stats" {
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Error("recording_stats: ReadOnlyHint not set")
			}
			return
		}
	}
	t.Error("recording_stats not in tools/list")
}

type failingRecordingStats struct{}

func (failingRecordingStats) RecordingCounts(context.Context, string, domain.RecordingCountOpts) ([]domain.RecordingCount, error) {
	return nil, errors.New("boom")
}

func TestRecordingStatsTool_Failures(t *testing.T) {
	env := newTestEnv(t, nil)
	env.createProject(t, "Alpha", "alpha")
	cs := env.connect(t, tokenRead, "alpha")
	if msg := callErr(t, cs, "recording_stats", map[string]any{"project": "missing"}); msg == "" {
		t.Error("want an error for an unknown project")
	}

	unwired := newTestEnv(t, func(d *Deps) { d.Recordings = nil })
	unwired.createProject(t, "Alpha", "alpha")
	if msg := callErr(t, unwired.connect(t, tokenRead, "alpha"), "recording_stats", nil); msg == "" {
		t.Error("want an error when recording stats are not wired")
	}

	broken := newTestEnv(t, func(d *Deps) { d.Recordings = failingRecordingStats{} })
	broken.createProject(t, "Alpha", "alpha")
	if msg := callErr(t, broken.connect(t, tokenRead, "alpha"), "recording_stats", nil); msg == "" {
		t.Error("want an error when the store fails")
	}
}
