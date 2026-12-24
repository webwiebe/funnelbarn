package pages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
)

// event is the part of a stored event the indexer reads.
type event struct {
	rowid                                   int64
	id, project, environment, session, name string
	url, referrerDomain, userHash, viewID   string
	utmSource, utmMedium, utmCampaign       string
	browser, os, device, country            string
	properties                              string
	at                                      time.Time
}

func readEvents(ctx context.Context, tx *sql.Tx, after int64) ([]event, error) {
	const q = `SELECT ` + eventColumns + ` FROM events WHERE rowid > ? ORDER BY rowid LIMIT ?`
	return queryEvents(ctx, tx, q, after, batchSize)
}

// queryEvents reads the events of a query that selects eventColumns.
func queryEvents(ctx context.Context, tx *sql.Tx, q string, args ...any) ([]event, error) {
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []event
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.rowid, &e.id, &e.project, &e.environment, &e.session, &e.name,
			&e.url, &e.referrerDomain, &e.userHash, &e.viewID,
			&e.utmSource, &e.utmMedium, &e.utmCampaign,
			&e.browser, &e.os, &e.device, &e.country,
			&e.properties, &e.at); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// apply folds one event into the visits. Bot traffic is not a visit.
func apply(ctx context.Context, tx *sql.Tx, e event) error {
	if e.device == "bot" {
		return nil
	}
	switch e.name {
	case "page_view":
		return addVisit(ctx, tx, e)
	case "page_engaged":
		return markEngaged(ctx, tx, e)
	case "web_vitals":
		return addMeasurements(ctx, tx, e)
	case "click_out":
		return addAction(ctx, tx, e, "destination")
	case "form_start", "form_submit":
		return addAction(ctx, tx, e, "form")
	}
	return nil
}

// visit is what a page view takes over from the ones around it in its session.
type visit struct {
	id                                int64
	environment, day, page, source    string
	utmSource, utmMedium, utmCampaign string
	returning                         bool
}

func addVisit(ctx context.Context, tx *sql.Tx, e event) error {
	page, ok := Key(e.url)
	if !ok {
		return nil
	}
	var seen int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM page_visits WHERE event_id = ?`, e.id).Scan(&seen); err != nil {
		return err
	}
	if seen > 0 {
		return nil
	}

	prev, next, err := neighbours(ctx, tx, e)
	if err != nil {
		return err
	}
	sess, err := sessionOf(ctx, tx, e)
	if err != nil {
		return err
	}

	v, previousPage, err := arrival(ctx, tx, e, sess, prev, page)
	if err != nil {
		return err
	}
	nextPage := ""
	if next != nil {
		nextPage = next.page
	}

	const insert = `INSERT INTO page_visits (
			event_id, project_id, environment, session_id, page_view_id, user_id_hash, page, occurred_at, day,
			source, utm_source, utm_medium, utm_campaign, previous_page, next_page,
			device, browser, os, country, connection_class, color_scheme, is_entry, is_exit, returning_visit)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	if _, err := tx.ExecContext(ctx, insert,
		e.id, e.project, e.environment, e.session, e.viewID, e.userHash, page, e.at, v.day,
		v.source, v.utmSource, v.utmMedium, v.utmCampaign, previousPage, nextPage,
		e.device, e.browser, e.os, e.country, sess.connectionClass, sess.colorScheme, prev == nil, next == nil, v.returning,
	); err != nil {
		return err
	}
	if err := join(ctx, tx, e, v, prev, next); err != nil {
		return err
	}
	if err := markDirty(ctx, tx, e.project, v.environment, v.day, v.page); err != nil {
		return err
	}
	return storedEarlier(ctx, tx, e)
}

// join links a new view to the views on either side of it. The pods hand events
// over in turn, so a view can be stored after one that happened later.
func join(ctx context.Context, tx *sql.Tx, e event, v visit, prev, next *visit) error {
	if prev != nil {
		const q = `UPDATE page_visits SET is_exit = 0, next_page = ? WHERE id = ?`
		if err := relink(ctx, tx, q, e.project, v.page, prev); err != nil {
			return err
		}
	}
	if next == nil {
		return nil
	}
	const q = `UPDATE page_visits SET is_entry = 0, previous_page = ? WHERE id = ?`
	if err := relink(ctx, tx, q, e.project, v.page, next); err != nil {
		return err
	}
	if prev != nil {
		return nil
	}
	return carryArrival(ctx, tx, e, v)
}

// relink points a neighbouring view at the new page.
func relink(ctx context.Context, tx *sql.Tx, q, project, page string, neighbour *visit) error {
	if _, err := tx.ExecContext(ctx, q, page, neighbour.id); err != nil {
		return err
	}
	return markDirty(ctx, tx, project, neighbour.environment, neighbour.day, neighbour.page)
}

// carryArrival gives the session's views the source, campaign and returning
// flag of the view that turned out to be its first.
func carryArrival(ctx context.Context, tx *sql.Tx, e event, v visit) error {
	const update = `UPDATE page_visits
		SET source = ?, utm_source = ?, utm_medium = ?, utm_campaign = ?, returning_visit = ?
		WHERE project_id = ? AND session_id = ?`
	if _, err := tx.ExecContext(ctx, update, v.source, v.utmSource, v.utmMedium, v.utmCampaign, v.returning,
		e.project, e.session); err != nil {
		return err
	}
	const dirty = `INSERT INTO page_dirty (project_id, environment, day, page)
		SELECT project_id, environment, day, page FROM page_visits WHERE project_id = ? AND session_id = ?
		ON CONFLICT DO NOTHING`
	_, err := tx.ExecContext(ctx, dirty, e.project, e.session)
	return err
}

// storedEarlier applies the follow-ups of this view that were stored before it
// and found nothing to attach to then.
func storedEarlier(ctx context.Context, tx *sql.Tx, e event) error {
	followUps, err := queryEvents(ctx, tx, followUpsOfView, e.session, e.project, e.rowid, e.at)
	if err != nil {
		return err
	}
	for _, f := range followUps {
		if f.viewID != e.viewID || (e.viewID == "" && f.url != e.url) {
			continue
		}
		if err := apply(ctx, tx, f); err != nil {
			return err
		}
	}
	return nil
}

// arrival says how the visitor came to be on a page. The source and campaign
// belong to the visit to the site, so every page of the session carries the
// ones it arrived with.
func arrival(ctx context.Context, tx *sql.Tx, e event, s session, prev *visit, page string) (visit, string, error) {
	v := visit{environment: e.environment, day: e.at.UTC().Format(time.DateOnly), page: page}
	if prev != nil {
		v.source, v.returning = prev.source, prev.returning
		v.utmSource, v.utmMedium, v.utmCampaign = prev.utmSource, prev.utmMedium, prev.utmCampaign
		return v, prev.page, nil
	}
	v.utmSource, v.utmMedium, v.utmCampaign = e.utmSource, e.utmMedium, e.utmCampaign
	if host, _, _ := strings.Cut(page, "/"); e.referrerDomain != host {
		v.source = e.referrerDomain
	}
	returning, err := seenBefore(ctx, tx, e, s)
	v.returning = returning
	return v, "", err
}

// neighbours returns the session's views just before and after the event.
func neighbours(ctx context.Context, tx *sql.Tx, e event) (prev, next *visit, err error) {
	if prev, err = visitAt(ctx, tx, visitBefore, e); err != nil {
		return nil, nil, err
	}
	next, err = visitAt(ctx, tx, visitAfter, e)
	return prev, next, err
}

// visitAt runs visitBefore or visitAfter and returns its view, or nil.
func visitAt(ctx context.Context, tx *sql.Tx, q string, e event) (*visit, error) {
	var v visit
	err := tx.QueryRowContext(ctx, q, e.project, e.session, e.at).Scan(&v.id, &v.environment, &v.day, &v.page,
		&v.source, &v.utmSource, &v.utmMedium, &v.utmCampaign, &v.returning)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

type session struct {
	ip, connectionClass, colorScheme string
}

func sessionOf(ctx context.Context, tx *sql.Tx, e event) (session, error) {
	const q = `SELECT COALESCE(ip, ''), COALESCE(connection_class, ''),
			CASE WHEN signals_collected = 1 THEN CASE WHEN dark_mode = 1 THEN 'dark' ELSE 'light' END ELSE '' END
		FROM sessions WHERE project_id = ? AND id = ?`
	var s session
	err := tx.QueryRowContext(ctx, q, e.project, e.session).Scan(&s.ip, &s.connectionClass, &s.colorScheme)
	if errors.Is(err, sql.ErrNoRows) {
		return session{}, nil
	}
	return s, err
}

// seenBefore reports whether this visitor had an earlier session: the same
// identified user, or the same address on the same kind of device. Both lookups
// go through an index, because they run for every entry view.
func seenBefore(ctx context.Context, tx *sql.Tx, e event, s session) (bool, error) {
	var found bool
	if e.userHash != "" {
		err := tx.QueryRowContext(ctx, earlierByUser, e.project, e.userHash, e.session, e.at).Scan(&found)
		if err != nil || found {
			return found, err
		}
	}
	if s.ip == "" {
		return false, nil
	}
	err := tx.QueryRowContext(ctx, earlierByAddress, s.ip, e.project, e.session, e.device, e.at).Scan(&found)
	return found, err
}

const (
	eventColumns = `rowid, id, project_id, environment, session_id, name,
		COALESCE(url, ''), COALESCE(referrer_domain, ''), COALESCE(user_id_hash, ''), COALESCE(page_view_id, ''),
		COALESCE(utm_source, ''), COALESCE(utm_medium, ''), COALESCE(utm_campaign, ''),
		COALESCE(browser, ''), COALESCE(os, ''), COALESCE(device_type, ''), COALESCE(country_code, ''),
		COALESCE(properties, ''), occurred_at`
	visitColumns = `id, environment, day, page, source, utm_source, utm_medium, utm_campaign, returning_visit`
	visitBefore  = `SELECT ` + visitColumns + ` FROM page_visits
		WHERE project_id = ? AND session_id = ? AND occurred_at <= ? ORDER BY occurred_at DESC, id DESC LIMIT 1`
	visitAfter = `SELECT ` + visitColumns + ` FROM page_visits
		WHERE project_id = ? AND session_id = ? AND occurred_at > ? ORDER BY occurred_at, id LIMIT 1`
	followUpsOfView = `SELECT ` + eventColumns + ` FROM events INDEXED BY idx_events_session
		WHERE session_id = ? AND project_id = ? AND rowid < ? AND occurred_at >= ?
		AND name IN ('page_engaged', 'web_vitals', 'click_out', 'form_start', 'form_submit')`
	earlierByUser = `SELECT EXISTS (SELECT 1 FROM page_visits
		WHERE project_id = ? AND user_id_hash = ? AND user_id_hash <> '' AND session_id <> ? AND occurred_at < ?)`
	earlierByAddress = `SELECT EXISTS (SELECT 1 FROM sessions
		WHERE ip = ? AND project_id = ? AND id <> ? AND COALESCE(device_type, '') = ? AND first_seen_at < ?)`
	viewByID = `SELECT id, environment, day, page FROM page_visits
		WHERE project_id = ? AND page_view_id = ? AND page_view_id <> '' LIMIT 1`
	viewByPage = `SELECT id, environment, day, page FROM page_visits
		WHERE project_id = ? AND session_id = ? AND page = ? ORDER BY occurred_at DESC, id DESC LIMIT 1`
)

// viewOf finds the visit a follow-up event belongs to: by page view id, or for
// an SDK that sends none, the session's latest view of the same page.
func viewOf(ctx context.Context, tx *sql.Tx, e event) (*visit, error) {
	q, args := viewByID, []any{e.project, e.viewID}
	if e.viewID == "" {
		page, ok := Key(e.url)
		if !ok {
			return nil, nil
		}
		q, args = viewByPage, []any{e.project, e.session, page}
	}
	var v visit
	err := tx.QueryRowContext(ctx, q, args...).Scan(&v.id, &v.environment, &v.day, &v.page)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func markEngaged(ctx context.Context, tx *sql.Tx, e event) error {
	v, err := viewOf(ctx, tx, e)
	if err != nil || v == nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE page_visits SET engaged = 1 WHERE id = ?`, v.id); err != nil {
		return err
	}
	return markDirty(ctx, tx, e.project, v.environment, v.day, v.page)
}

// addMeasurements stores what was measured on the view: load timings and what
// the visitor did. They do not enter the daily totals. A view can report more
// than once, and the furthest it got counts.
func addMeasurements(ctx context.Context, tx *sql.Tx, e event) error {
	var m struct {
		TTFB, FCP, LCP *float64
		ScrollDepth    *float64 `json:"scroll_depth"`
		VisibleMS      *float64 `json:"visible_ms"`
		Clicks         *float64 `json:"clicks"`
	}
	if json.Unmarshal([]byte(e.properties), &m) != nil {
		return nil // properties are free-form; a bad payload has no timings
	}
	v, err := viewOf(ctx, tx, e)
	if err != nil || v == nil {
		return err
	}
	depth := counted(m.ScrollDepth, maxDepth)
	visible := counted(m.VisibleMS, maxVisibleMS)
	clicks := counted(m.Clicks, maxClicks)
	// MAX of two values is NULL when either is, so COALESCE picks the one there is.
	const q = `UPDATE page_visits SET
		ttfb_ms = COALESCE(?, ttfb_ms), fcp_ms = COALESCE(?, fcp_ms), lcp_ms = COALESCE(?, lcp_ms),
		scroll_depth = COALESCE(MAX(scroll_depth, ?), ?, scroll_depth),
		visible_ms = COALESCE(MAX(visible_ms, ?), ?, visible_ms),
		clicks = COALESCE(MAX(clicks, ?), ?, clicks)
		WHERE id = ?`
	_, err = tx.ExecContext(ctx, q, m.TTFB, m.FCP, m.LCP, depth, depth, visible, visible, clicks, clicks, v.id)
	return err
}

// Limits on what a browser can claim.
const (
	maxDepth     = 100
	maxVisibleMS = 24 * 60 * 60 * 1000
	maxClicks    = 100_000
	maxActionLen = 200
)

// counted is a reported count brought within its limit, or nil.
func counted(v *float64, limit int64) *int64 {
	if v == nil || *v < 0 {
		return nil
	}
	n := int64(math.Round(math.Min(*v, float64(limit))))
	return &n
}

// addAction records one thing done on a view, named by the given property.
func addAction(ctx context.Context, tx *sql.Tx, e event, property string) error {
	var props map[string]any
	if json.Unmarshal([]byte(e.properties), &props) != nil {
		return nil
	}
	value, _ := props[property].(string)
	if value == "" {
		return nil
	}
	if r := []rune(value); len(r) > maxActionLen {
		value = string(r[:maxActionLen])
	}
	v, err := viewOf(ctx, tx, e)
	if err != nil || v == nil {
		return err
	}
	const q = `INSERT INTO page_actions (event_id, visit_id, kind, value) VALUES (?, ?, ?, ?)
		ON CONFLICT DO NOTHING`
	_, err = tx.ExecContext(ctx, q, e.id, v.id, e.name, value)
	return err
}

func markDirty(ctx context.Context, tx *sql.Tx, project, environment, day, page string) error {
	const q = `INSERT INTO page_dirty (project_id, environment, day, page) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`
	_, err := tx.ExecContext(ctx, q, project, environment, day, page)
	return err
}
