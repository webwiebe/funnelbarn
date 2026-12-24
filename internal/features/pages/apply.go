package pages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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
	const q = `SELECT rowid, id, project_id, environment, session_id, name,
			COALESCE(url, ''), COALESCE(referrer_domain, ''), COALESCE(user_id_hash, ''), COALESCE(page_view_id, ''),
			COALESCE(utm_source, ''), COALESCE(utm_medium, ''), COALESCE(utm_campaign, ''),
			COALESCE(browser, ''), COALESCE(os, ''), COALESCE(device_type, ''), COALESCE(country_code, ''),
			COALESCE(properties, ''), occurred_at
		FROM events WHERE rowid > ? ORDER BY rowid LIMIT ?`
	rows, err := tx.QueryContext(ctx, q, after, batchSize)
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
		return addVitals(ctx, tx, e)
	}
	return nil
}

// visit is what a session's next page view takes over from the one before it.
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

	prev, err := lastVisit(ctx, tx, e)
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

	const insert = `INSERT INTO page_visits (
			event_id, project_id, environment, session_id, page_view_id, user_id_hash, page, occurred_at, day,
			source, utm_source, utm_medium, utm_campaign, previous_page,
			device, browser, os, country, connection_class, color_scheme, is_entry, is_exit, returning_visit)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`
	if _, err := tx.ExecContext(ctx, insert,
		e.id, e.project, e.environment, e.session, e.viewID, e.userHash, page, e.at, v.day,
		v.source, v.utmSource, v.utmMedium, v.utmCampaign, previousPage,
		e.device, e.browser, e.os, e.country, sess.connectionClass, sess.colorScheme, prev == nil, v.returning,
	); err != nil {
		return err
	}
	if prev != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE page_visits SET is_exit = 0, next_page = ? WHERE id = ?`, page, prev.id); err != nil {
			return err
		}
		if err := markDirty(ctx, tx, e.project, prev.environment, prev.day, prev.page); err != nil {
			return err
		}
	}
	return markDirty(ctx, tx, e.project, v.environment, v.day, v.page)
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

// lastVisit is the session's latest page view so far, or nil.
func lastVisit(ctx context.Context, tx *sql.Tx, e event) (*visit, error) {
	const q = `SELECT id, environment, day, page, source, utm_source, utm_medium, utm_campaign, returning_visit
		FROM page_visits WHERE project_id = ? AND session_id = ? ORDER BY occurred_at DESC, id DESC LIMIT 1`
	var v visit
	err := tx.QueryRowContext(ctx, q, e.project, e.session).Scan(&v.id, &v.environment, &v.day, &v.page,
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

// addVitals stores load timings on the view. They do not enter the daily totals.
func addVitals(ctx context.Context, tx *sql.Tx, e event) error {
	var m struct {
		TTFB, FCP, LCP *float64
	}
	if json.Unmarshal([]byte(e.properties), &m) != nil {
		return nil // properties are free-form; a bad payload has no timings
	}
	v, err := viewOf(ctx, tx, e)
	if err != nil || v == nil {
		return err
	}
	const q = `UPDATE page_visits SET
		ttfb_ms = COALESCE(?, ttfb_ms), fcp_ms = COALESCE(?, fcp_ms), lcp_ms = COALESCE(?, lcp_ms) WHERE id = ?`
	_, err = tx.ExecContext(ctx, q, m.TTFB, m.FCP, m.LCP, v.id)
	return err
}

func markDirty(ctx context.Context, tx *sql.Tx, project, environment, day, page string) error {
	const q = `INSERT INTO page_dirty (project_id, environment, day, page) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`
	_, err := tx.ExecContext(ctx, q, project, environment, day, page)
	return err
}
