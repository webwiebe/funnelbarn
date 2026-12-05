package abtests_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/features/abtests"
	"github.com/wiebe-xyz/funnelbarn/internal/repository/repotest"
)

func TestStore_CreateABTest(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ab := abtests.NewStore(s.DB(), s.ReadDB())

	p, err := s.CreateProject(ctx, "Proj", "proj-abtest")
	require.NoError(t, err)

	test, err := ab.CreateABTest(ctx, abtests.ABTest{
		ProjectID:       p.ID,
		Name:            "Button Color Test",
		Status:          "running",
		ConversionEvent: "purchase",
	})
	require.NoError(t, err)
	assert.NotEmpty(t, test.ID)
	assert.Equal(t, "Button Color Test", test.Name)
	assert.Equal(t, "running", test.Status)
	assert.Equal(t, "purchase", test.ConversionEvent)
	assert.Equal(t, p.ID, test.ProjectID)
	assert.False(t, test.CreatedAt.IsZero())

	got, err := ab.ABTestByID(ctx, test.ID)
	require.NoError(t, err)
	assert.Equal(t, test.ID, got.ID)
	assert.Equal(t, "Button Color Test", got.Name)
}

func TestStore_ABTestByID_NotFound(t *testing.T) {
	s := repotest.Open(t)
	ab := abtests.NewStore(s.DB(), s.ReadDB())

	_, err := ab.ABTestByID(context.Background(), "nonexistent")
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func TestStore_ListABTests(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ab := abtests.NewStore(s.DB(), s.ReadDB())

	p, err := s.CreateProject(ctx, "Proj", "proj-listabtests")
	require.NoError(t, err)

	_, err = ab.CreateABTest(ctx, abtests.ABTest{ProjectID: p.ID, Name: "Test A", Status: "running", ConversionEvent: "click"})
	require.NoError(t, err)
	_, err = ab.CreateABTest(ctx, abtests.ABTest{ProjectID: p.ID, Name: "Test B", Status: "paused", ConversionEvent: "signup"})
	require.NoError(t, err)

	tests, err := ab.ListABTests(ctx, p.ID)
	require.NoError(t, err)
	assert.Len(t, tests, 2)
}

func TestStore_AnalyzeABTest_EmptyHasTwoArms(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ab := abtests.NewStore(s.DB(), s.ReadDB())

	p, err := s.CreateProject(ctx, "Proj", "proj-analyzeab")
	require.NoError(t, err)
	test, err := ab.CreateABTest(ctx, abtests.ABTest{ProjectID: p.ID, Name: "Test", Status: "running", ConversionEvent: "purchase"})
	require.NoError(t, err)

	now := time.Now().UTC()
	results, err := ab.AnalyzeABTest(ctx, test, "", now.Add(-time.Hour), now.Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, results, 2)
	assert.Equal(t, "control", results[0].Variant)
	assert.Equal(t, "variant", results[1].Variant)
}

func TestStore_AnalyzeABTest_RejectsBadFilter(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ab := abtests.NewStore(s.DB(), s.ReadDB())

	now := time.Now().UTC()
	_, err := ab.AnalyzeABTest(ctx, abtests.ABTest{ControlFilter: "{not json"}, "", now.Add(-time.Hour), now)
	require.Error(t, err)
	_, err = ab.AnalyzeABTest(ctx, abtests.ABTest{VariantFilter: "{not json"}, "", now.Add(-time.Hour), now)
	require.Error(t, err)
}

func TestStore_AnalyzeABTest_FiltersByEnvironment(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ab := abtests.NewStore(s.DB(), s.ReadDB())
	p, err := s.CreateProject(ctx, "ABEnv", "ab-env")
	require.NoError(t, err)
	test, err := ab.CreateABTest(ctx, abtests.ABTest{ProjectID: p.ID, Name: "T", Status: "running", ConversionEvent: "purchase"})
	require.NoError(t, err)

	now := time.Now().UTC()
	n := 0
	add := func(env, session, name string) {
		n++
		require.NoError(t, s.InsertEvent(ctx, domain.Event{
			ID: "ev" + string(rune('a'+n)), ProjectID: p.ID, SessionID: session, Name: name, Environment: env,
			IngestID: "ing" + string(rune('a'+n)), OccurredAt: now,
		}))
	}
	add("production", "s1", "page_view")
	add("production", "s1", "purchase")
	add("staging", "s2", "page_view")
	add("staging", "s3", "page_view")

	for _, c := range []struct {
		env               string
		total, conversion int64
	}{{"", 3, 1}, {"production", 1, 1}, {"staging", 2, 0}, {"test", 0, 0}} {
		res, err := ab.AnalyzeABTest(ctx, test, c.env, now.Add(-time.Hour), now.Add(time.Hour))
		require.NoError(t, err)
		require.Len(t, res, 2)
		assert.Equal(t, c.total, res[0].Total, "total env=%q", c.env)
		assert.Equal(t, c.conversion, res[0].Conversions, "conversions env=%q", c.env)
	}
}

// A bool property reads back as 1 or 0 and matched no filter word (#627).
func TestStore_AnalyzeABTest_FiltersOnBoolProperty(t *testing.T) {
	ctx := context.Background()
	s := repotest.Open(t)
	ab := abtests.NewStore(s.DB(), s.ReadDB())
	p, err := s.CreateProject(ctx, "ABBool", "ab-bool")
	require.NoError(t, err)
	test, err := ab.CreateABTest(ctx, abtests.ABTest{
		ProjectID: p.ID, Name: "T", Status: "running", ConversionEvent: "purchase",
		ControlFilter: `{"property":"pro","value":"false"}`,
		VariantFilter: `{"property":"pro","value":"true"}`,
	})
	require.NoError(t, err)

	now := time.Now().UTC()
	for i, e := range []struct{ session, name, props string }{
		{"s1", "page_view", `{"pro":true}`},
		{"s1", "purchase", `{}`},
		{"s2", "page_view", `{"pro":true}`},
		{"s3", "page_view", `{"pro":false}`},
	} {
		id := "bool" + string(rune('a'+i))
		require.NoError(t, s.InsertEvent(ctx, domain.Event{
			ID: id, ProjectID: p.ID, SessionID: e.session, Name: e.name, Environment: "production",
			Properties: e.props, IngestID: "ing-" + id, OccurredAt: now,
		}))
	}

	res, err := ab.AnalyzeABTest(ctx, test, "", now.Add(-time.Hour), now.Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, res, 2)
	assert.Equal(t, int64(1), res[0].Total, "control")
	assert.Equal(t, int64(2), res[1].Total, "variant")
	assert.Equal(t, int64(1), res[1].Conversions, "variant conversions")
}
