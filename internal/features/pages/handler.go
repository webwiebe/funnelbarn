package pages

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/wiebe-xyz/funnelbarn/internal/environment"
	"github.com/wiebe-xyz/funnelbarn/internal/httpx"
	"github.com/wiebe-xyz/funnelbarn/internal/timerange"
	"github.com/wiebe-xyz/funnelbarn/internal/tracing"
)

const (
	defaultLimit = 50
	maxLimit     = 250
	maxSearchLen = 200
	// recordingsLimit is how many recordings a screen shows unless asked.
	recordingsLimit = 10
	// visitsLimit is how many visits of one visitor a screen shows unless asked.
	visitsLimit = 10
	maxVisits   = 100
	maxPageLen  = 2000
	maxValueLen = 2000

	// noValue is how a filter asks for the views nothing was recorded for.
	noValue = "(none)"
)

// API is what the page handlers read through.
type API interface {
	List(ctx context.Context, q ListQuery) (Listing, error)
	Detail(ctx context.Context, q DetailQuery) (Detail, error)
	Overview(ctx context.Context, q ListQuery) (Overview, error)
	Recordings(ctx context.Context, q DetailQuery, limit, offset int) (Recordings, error)
	Visitors(ctx context.Context, q VisitorsQuery) (Visitors, error)
	Visitor(ctx context.Context, projectID, environment, sessionID string, limit, offset int) (Visitor, error)
}

var _ API = (*ReadStore)(nil)

// Handler serves the page routes. The API server registers them behind its
// session or token middleware.
type Handler struct {
	api API
}

// NewHandler returns the page handlers over api.
func NewHandler(api API) *Handler {
	return &Handler{api: api}
}

// List reports the pages of a project over ?from/?to (or ?range), optionally
// for one ?device and a ?q part of the address, sorted by ?sort and ?order,
// ?limit rows from ?offset.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	q, err := listQuery(r.URL.Query())
	if err != nil {
		httpx.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	q.ProjectID = r.PathValue("id")
	q.Environment = environment.FromContext(r.Context())

	ctx, span := tracing.StartSpan(r.Context(), "pages.list", attribute.String("project.id", q.ProjectID))
	defer span.End()

	out, err := h.api.List(ctx, q)
	if err != nil {
		tracing.RecordError(span, err)
		httpx.MapServiceError(w, err, "handleListPages")
		return
	}
	span.SetAttributes(attribute.Int("pages.count", len(out.Pages)))
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Overview reports the pages at a glance under the list's ?range, ?device and ?q.
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	q, err := listQuery(r.URL.Query())
	if err != nil {
		httpx.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	q.ProjectID = r.PathValue("id")
	q.Environment = environment.FromContext(r.Context())

	ctx, span := tracing.StartSpan(r.Context(), "pages.overview", attribute.String("project.id", q.ProjectID))
	defer span.End()

	out, err := h.api.Overview(ctx, q)
	if err != nil {
		tracing.RecordError(span, err)
		httpx.MapServiceError(w, err, "handlePagesOverview")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Detail reports one ?page of a project over ?from/?to (or ?range). Every
// breakdown it returns is also a filter parameter, with (none) for the views
// that have no value.
func (h *Handler) Detail(w http.ResponseWriter, r *http.Request) {
	q, err := detailQuery(r.URL.Query())
	if err != nil {
		httpx.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	q.ProjectID = r.PathValue("id")
	q.Environment = environment.FromContext(r.Context())

	ctx, span := tracing.StartSpan(r.Context(), "pages.detail", attribute.String("project.id", q.ProjectID))
	defer span.End()

	out, err := h.api.Detail(ctx, q)
	if err != nil {
		tracing.RecordError(span, err)
		httpx.MapServiceError(w, err, "handlePageDetail")
		return
	}
	span.SetAttributes(attribute.Int64("pages.views", out.Totals.Views))
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Recordings lists the recordings of sessions that saw ?page, under the same
// filters as Detail, newest first, ?limit rows from ?offset.
func (h *Handler) Recordings(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	q, err := detailQuery(v)
	if err != nil {
		httpx.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	limit, err := intParam(v, "limit", recordingsLimit, 1, maxLimit)
	if err != nil {
		httpx.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	offset, err := intParam(v, "offset", 0, 0, 1<<31)
	if err != nil {
		httpx.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	q.ProjectID = r.PathValue("id")
	q.Environment = environment.FromContext(r.Context())

	ctx, span := tracing.StartSpan(r.Context(), "pages.recordings", attribute.String("project.id", q.ProjectID))
	defer span.End()

	out, err := h.api.Recordings(ctx, q, limit, offset)
	if err != nil {
		tracing.RecordError(span, err)
		httpx.MapServiceError(w, err, "handlePageRecordings")
		return
	}
	span.SetAttributes(attribute.Int("pages.recordings", len(out.Recordings)))
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Visitors lists who saw the pages, or one ?page, under the same filters as
// Detail. ?repeat=1 keeps those who came more than once.
func (h *Handler) Visitors(w http.ResponseWriter, r *http.Request) {
	q, err := visitorsQuery(r.URL.Query())
	if err != nil {
		httpx.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	q.ProjectID = r.PathValue("id")
	q.Environment = environment.FromContext(r.Context())

	ctx, span := tracing.StartSpan(r.Context(), "pages.visitors", attribute.String("project.id", q.ProjectID))
	defer span.End()

	out, err := h.api.Visitors(ctx, q)
	if err != nil {
		tracing.RecordError(span, err)
		httpx.MapServiceError(w, err, "handlePageVisitors")
		return
	}
	span.SetAttributes(attribute.Int("pages.visitors", len(out.Visitors)))
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Visitor reports what the visitor behind ?session did, ?limit visits from
// ?offset. The session names the visitor so that no address appears in a URL.
func (h *Handler) Visitor(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	session := v.Get("session")
	if session == "" || len(session) > maxValueLen {
		httpx.JSONError(w, "session is required", http.StatusBadRequest)
		return
	}
	limit, err := intParam(v, "limit", visitsLimit, 1, maxVisits)
	if err != nil {
		httpx.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	offset, err := intParam(v, "offset", 0, 0, 1<<31)
	if err != nil {
		httpx.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	projectID := r.PathValue("id")

	ctx, span := tracing.StartSpan(r.Context(), "pages.visitor", attribute.String("project.id", projectID))
	defer span.End()

	out, err := h.api.Visitor(ctx, projectID, environment.FromContext(r.Context()), session, limit, offset)
	if errors.Is(err, ErrNoVisitor) {
		httpx.JSONError(w, ErrNoVisitor.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		tracing.RecordError(span, err)
		httpx.MapServiceError(w, err, "handlePageVisitor")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func visitorsQuery(v url.Values) (VisitorsQuery, error) {
	filtered, err := filterQuery(v)
	if err != nil {
		return VisitorsQuery{}, err
	}
	q := VisitorsQuery{DetailQuery: filtered}
	repeat, err := oneOf(v, "repeat", "0", "0", "1")
	if err != nil {
		return VisitorsQuery{}, err
	}
	q.Repeat = repeat == "1"
	if q.Sort = v.Get("sort"); q.Sort == "" {
		q.Sort = "last_seen"
	}
	if _, ok := visitorSortColumns[q.Sort]; !ok {
		return VisitorsQuery{}, fmt.Errorf("unknown sort %q", q.Sort)
	}
	order, err := oneOf(v, "order", "desc", "asc", "desc")
	if err != nil {
		return VisitorsQuery{}, err
	}
	q.Ascending = order == "asc"
	if q.Limit, err = intParam(v, "limit", defaultLimit, 1, maxLimit); err != nil {
		return VisitorsQuery{}, err
	}
	q.Offset, err = intParam(v, "offset", 0, 0, 1<<31)
	return q, err
}

// detailQuery is filterQuery for a call that is about one page.
func detailQuery(v url.Values) (DetailQuery, error) {
	q, err := filterQuery(v)
	if err == nil && q.Page == "" {
		err = errors.New("page is required")
	}
	return q, err
}

func filterQuery(v url.Values) (DetailQuery, error) {
	rng, err := timerange.ParseStrict(v)
	if err != nil {
		return DetailQuery{}, err
	}
	q := DetailQuery{From: rng.From, To: rng.To, Page: v.Get("page"), Filters: map[string]string{}}
	if len(q.Page) > maxPageLen {
		return DetailQuery{}, errors.New("page is too long")
	}
	for _, d := range dimensions {
		value := v.Get(d.name)
		if len(value) > maxValueLen {
			return DetailQuery{}, fmt.Errorf("%s is too long", d.name)
		}
		switch value {
		case "":
		case noValue:
			q.Filters[d.name] = ""
		default:
			q.Filters[d.name] = value
		}
	}
	return q, nil
}

func listQuery(v url.Values) (ListQuery, error) {
	rng, err := timerange.ParseStrict(v)
	if err != nil {
		return ListQuery{}, err
	}
	q := ListQuery{From: rng.From, To: rng.To, Search: strings.TrimSpace(v.Get("q"))}
	if len(q.Search) > maxSearchLen {
		return ListQuery{}, errors.New("q is too long")
	}
	if q.Device, err = oneOf(v, "device", "", "desktop", "mobile", "tablet"); err != nil {
		return ListQuery{}, err
	}
	if q.Sort = v.Get("sort"); q.Sort == "" {
		q.Sort = "views"
	}
	if _, ok := sortColumns[q.Sort]; !ok {
		return ListQuery{}, fmt.Errorf("unknown sort %q", q.Sort)
	}
	// Addresses read best from the top, numbers from the highest.
	fallback := "desc"
	if q.Sort == "page" {
		fallback = "asc"
	}
	order, err := oneOf(v, "order", fallback, "asc", "desc")
	if err != nil {
		return ListQuery{}, err
	}
	q.Ascending = order == "asc"
	if q.Limit, err = intParam(v, "limit", defaultLimit, 1, maxLimit); err != nil {
		return ListQuery{}, err
	}
	q.Offset, err = intParam(v, "offset", 0, 0, 1<<31)
	return q, err
}

func oneOf(v url.Values, name, fallback string, allowed ...string) (string, error) {
	got := v.Get(name)
	if got == "" {
		return fallback, nil
	}
	for _, a := range allowed {
		if got == a {
			return got, nil
		}
	}
	return "", fmt.Errorf("%s must be one of %s", name, strings.TrimLeft(strings.Join(allowed, ", "), ", "))
}

func intParam(v url.Values, name string, fallback, lowest, highest int) (int, error) {
	raw := v.Get(name)
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < lowest || n > highest {
		return 0, fmt.Errorf("%s must be a number from %d to %d", name, lowest, highest)
	}
	return n, nil
}
