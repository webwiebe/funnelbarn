package api

import (
	"github.com/wiebe-xyz/funnelbarn/internal/domain"
	"github.com/wiebe-xyz/funnelbarn/internal/features/pages"
)

// newPagesHandler returns nil when the server has no page queries, which leaves
// the routes unregistered.
func newPagesHandler(api pages.API) *pages.Handler {
	if api == nil {
		return nil
	}
	return pages.NewHandler(api)
}

// registerPageRoutes serves the page insights (specs/014). Like the other
// read-only analytics routes they also accept a project-scoped analytics:read
// token.
func (s *Server) registerPageRoutes() {
	if s.pages == nil {
		return
	}
	s.mux.HandleFunc("GET /api/v1/projects/{id}/pages",
		s.requireSessionOrToken(domain.APIKeyScopeAnalyticsRead, s.withEnvironment("handleListPages", s.pages.List)))
	s.mux.HandleFunc("GET /api/v1/projects/{id}/pages/overview",
		s.requireSessionOrToken(domain.APIKeyScopeAnalyticsRead, s.withEnvironment("handlePagesOverview", s.pages.Overview)))
	// Recordings show what a visitor did, so like the recording list this takes
	// a session and no token.
	s.mux.HandleFunc("GET /api/v1/projects/{id}/pages/recordings",
		s.requireSession(s.withEnvironment("handlePageRecordings", s.pages.Recordings)))
	// Visitors carry addresses and everything one person did: session only.
	s.mux.HandleFunc("GET /api/v1/projects/{id}/pages/visitors",
		s.requireSession(s.withEnvironment("handlePageVisitors", s.pages.Visitors)))
	s.mux.HandleFunc("GET /api/v1/projects/{id}/pages/visitor",
		s.requireSession(s.withEnvironment("handlePageVisitor", s.pages.Visitor)))
	s.mux.HandleFunc("GET /api/v1/projects/{id}/pages/detail",
		s.requireSessionOrToken(domain.APIKeyScopeAnalyticsRead, s.withEnvironment("handlePageDetail", s.pages.Detail)))
}
