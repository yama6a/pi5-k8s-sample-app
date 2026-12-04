package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yama6a/gokit/v2/pgstoretest"
	"go.uber.org/zap"

	"github.com/yama6a/cluster-sampleapp/api"
	"github.com/yama6a/cluster-sampleapp/data"
	"github.com/yama6a/cluster-sampleapp/internal/handler"
	"github.com/yama6a/cluster-sampleapp/internal/store"
)

// Follows the Docker Hub postgres image, so it may run one major ahead of the
// chart's postgresVersion, which waits for CloudNativePG.
const pgMajor = 19

func newStore(t *testing.T) *store.Store {
	t.Helper()

	return store.New(pgstoretest.NewDB(t, pgMajor, data.FS))
}

func TestListUsers(t *testing.T) {
	t.Parallel()

	st := newStore(t)

	// Seed two users with distinct creation times so ordering (oldest first) is observable.
	older := uuid.NewString()
	newer := uuid.NewString()
	require.NoError(t, st.CreateUser(t.Context(), older, time.Now().Add(-time.Hour)))
	require.NoError(t, st.CreateUser(t.Context(), newer, time.Now()))

	router := chi.NewRouter()
	// GET /users never touches the audit store, so nil is safe here.
	api.HandlerFromMux(handler.NewServer(st, nil, zap.NewNop()), router)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/users", nil)
	require.NoError(t, err)

	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Contains(t, resp.Header.Get("Content-Type"), "application/json")

	var users []store.User
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&users))
	require.Len(t, users, 2)

	// Oldest first, and every user has a UUID + a valid UTC timestamp.
	assert.Equal(t, older, users[0].ID)
	assert.Equal(t, newer, users[1].ID)
	for _, u := range users {
		_, perr := uuid.Parse(u.ID)
		require.NoError(t, perr)
		assert.False(t, u.CreatedAt.IsZero())
	}
}
