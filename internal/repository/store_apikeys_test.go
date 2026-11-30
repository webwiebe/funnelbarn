package repository_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --------------------------------------------------------------------------
// API Keys
// --------------------------------------------------------------------------

func TestStore_CreateAPIKey(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-apikey")
	require.NoError(t, err)

	k, err := s.CreateAPIKey(ctx, "my-key", p.ID, "abc123sha256hashvalue0000000000000000000000000000000000000000001", "ingest")
	require.NoError(t, err)
	assert.NotEmpty(t, k.ID)
	assert.Equal(t, "my-key", k.Name)
	assert.Equal(t, p.ID, k.ProjectID)
	assert.Equal(t, "ingest", k.Scope)
	assert.False(t, k.CreatedAt.IsZero())
}

func TestStore_ListAPIKeys_ByProject(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p1, err := s.CreateProject(ctx, "Proj1", "proj1-apikey")
	require.NoError(t, err)
	p2, err := s.CreateProject(ctx, "Proj2", "proj2-apikey")
	require.NoError(t, err)

	_, err = s.CreateAPIKey(ctx, "key-p1", p1.ID, "hash1111111111111111111111111111111111111111111111111111111111111", "ingest")
	require.NoError(t, err)
	_, err = s.CreateAPIKey(ctx, "key-p2", p2.ID, "hash2222222222222222222222222222222222222222222222222222222222222", "full")
	require.NoError(t, err)

	keys, err := s.ListAPIKeys(ctx, p1.ID)
	require.NoError(t, err)
	require.Len(t, keys, 1)
	assert.Equal(t, "key-p1", keys[0].Name)
}

func TestStore_DeleteAPIKey(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-deletekey")
	require.NoError(t, err)

	k, err := s.CreateAPIKey(ctx, "temp-key", p.ID, "hash3333333333333333333333333333333333333333333333333333333333333", "ingest")
	require.NoError(t, err)

	err = s.DeleteAPIKey(ctx, k.ID)
	require.NoError(t, err)

	keys, err := s.ListAPIKeys(ctx, p.ID)
	require.NoError(t, err)
	assert.Empty(t, keys)
}

func TestStore_ValidAPIKeySHA256_Found(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-validkey")
	require.NoError(t, err)

	const hash = "hash4444444444444444444444444444444444444444444444444444444444444"
	_, err = s.CreateAPIKey(ctx, "lookup-key", p.ID, hash, "ingest")
	require.NoError(t, err)

	projectID, scope, found, err := s.ValidAPIKeySHA256(ctx, hash)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, p.ID, projectID)
	assert.Equal(t, "ingest", scope)
}

func TestStore_ValidAPIKeySHA256_NotFound(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, _, found, err := s.ValidAPIKeySHA256(ctx, "nonexistent-hash")
	require.NoError(t, err)
	assert.False(t, found)
}

func TestStore_TouchAPIKey(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-touchkey")
	require.NoError(t, err)

	const hash = "hash5555555555555555555555555555555555555555555555555555555555555"
	_, err = s.CreateAPIKey(ctx, "touch-key", p.ID, hash, "ingest")
	require.NoError(t, err)

	err = s.TouchAPIKey(ctx, hash)
	require.NoError(t, err)

	// Verify last_used_at was updated via direct query on DB.
	var lastUsedAt sql.NullTime
	err = s.DB().QueryRowContext(ctx, `SELECT last_used_at FROM api_keys WHERE key_hash = ?`, hash).Scan(&lastUsedAt)
	require.NoError(t, err)
	assert.True(t, lastUsedAt.Valid)
}

func TestListAPIKeys(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-list")
	require.NoError(t, err)

	_, err = s.CreateAPIKey(ctx, "key-1", p.ID, "hash1111111111111111111111111111111111111111111111111111111111111", "ingest")
	require.NoError(t, err)
	_, err = s.CreateAPIKey(ctx, "key-2", p.ID, "hash2222222222222222222222222222222222222222222222222222222222222", "full")
	require.NoError(t, err)

	keys, err := s.ListAPIKeys(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, keys, 2)
}

func TestValidAPIKeySHA256(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "Proj", "proj-valid")
	require.NoError(t, err)

	const hash = "hash4444444444444444444444444444444444444444444444444444444444444"
	_, err = s.CreateAPIKey(ctx, "lookup-key", p.ID, hash, "ingest")
	require.NoError(t, err)

	projectID, scope, found, err := s.ValidAPIKeySHA256(ctx, hash)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, p.ID, projectID)
	require.Equal(t, "ingest", scope)

	_, _, found, err = s.ValidAPIKeySHA256(ctx, "notexist")
	require.NoError(t, err)
	require.False(t, found)
}
