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
	maxPageLen      = 2000
	maxValueLen     = 2000

	// noValue is how a filter asks for the views nothing was recorded for.
	noValue = "(none)"
)

// API is what the page handlers read through.
type API interface {
	List(ctx context.Context, q ListQuery) (Listing, error)
	Detail(ctx context.Context, q DetailQuery) (Detail, error)
	Overview(ctx context.Context, q ListQuery) (Overview, error)
	Recordings(ctx context.Context, q DetailQuery, limit, offset int) (Recordings, error)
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

func detailQuery(v url.Values) (DetailQuery, error) {
	rng, err := timerange.ParseStrict(v)
	if err != nil {
		return DetailQuery{}, err
	}
	q := DetailQuery{From: rng.From, To: rng.To, Page: v.Get("page"), Filters: map[string]string{}}
	if q.Page == "" || len(q.Page) > maxPageLen {
		return DetailQuery{}, errors.New("page is required")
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
