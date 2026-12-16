package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"ztix/internal/domain"
	"ztix/internal/event"
)

// CatalogRepository mengimplementasikan order.Catalog dan event.Repository.
type CatalogRepository struct{ db *DB }

func NewCatalogRepository(db *DB) *CatalogRepository { return &CatalogRepository{db: db} }

// eventCols selalu dipakai dengan "FROM events" tanpa alias. Tiga kolom
// terakhir diturunkan: harga termurah, waktu banner terakhir diubah, dan waktu
// denah terakhir diubah. Kolom venue_map_url tidak dibaca lagi sejak denah
// disimpan di bucket (migrasi 0006).
//
// Harga termurah: harga zona berdiri, ditambah harga Reguler/VIP zona kursi
// hanya bila kelas itu punya kursi yang tidak diblokir. EXISTS berhenti di
// kursi pertama, jadi tetap murah untuk venue dengan banyak kursi.
const eventCols = `id, organizer_id, title, venue_name, start_at, sales_start, sales_end,
	status, max_tickets_per_order, hold_minutes, layout_locked, venue_capacity,
	(SELECT min(p) FROM (
	    SELECT z.price AS p FROM zones z WHERE z.event_id = events.id AND z.type = 'STANDING'
	    UNION ALL
	    SELECT z.price_regular FROM zones z WHERE z.event_id = events.id AND z.type = 'SEATED'
	       AND EXISTS (SELECT 1 FROM seats s WHERE s.zone_id = z.id AND s.seat_class = 'REGULAR' AND s.status <> 'BLOCKED')
	    UNION ALL
	    SELECT z.price_vip FROM zones z WHERE z.event_id = events.id AND z.type = 'SEATED'
	       AND EXISTS (SELECT 1 FROM seats s WHERE s.zone_id = z.id AND s.seat_class = 'VIP' AND s.status <> 'BLOCKED')
	) prices),
	COALESCE((SELECT m.updated_at FROM event_media m WHERE m.event_id = events.id AND m.kind = 'BANNER'),
	         (SELECT b.updated_at FROM event_banners b WHERE b.event_id = events.id)),
	(SELECT m.updated_at FROM event_media m WHERE m.event_id = events.id AND m.kind = 'VENUE_MAP')`

func scanEvent(row interface{ Scan(...any) error }) (domain.Event, error) {
	var e domain.Event
	var minPrice sql.NullInt64
	var banner, venueMap sql.NullTime
	var capacity sql.NullInt64
	err := row.Scan(&e.ID, &e.OrganizerID, &e.Title, &e.VenueName, &e.StartAt,
		&e.SalesStart, &e.SalesEnd, &e.Status, &e.MaxTicketsPerOrder, &e.HoldMinutes, &e.LayoutLocked,
		&capacity, &minPrice, &banner, &venueMap)
	if capacity.Valid {
		c := int(capacity.Int64)
		e.VenueCapacity = &c
	}
	if minPrice.Valid {
		v := minPrice.Int64
		e.MinPrice = &v
	}
	if banner.Valid {
		t := banner.Time
		e.BannerUpdatedAt = &t
	}
	if venueMap.Valid {
		t := venueMap.Time
		e.VenueMapUpdatedAt = &t
	}
	return e, err
}

// ---------- Gambar event (banner dan denah) ----------

// SaveMedia mengganti catatan gambar dan mengembalikan path objek lama.
// Baris lama dikunci lebih dulu agar dua unggahan bersamaan tidak sama-sama
// mengira tidak ada objek lama. Banner lama berbentuk bytea dihapus sekalian.
func (r *CatalogRepository) SaveMedia(ctx context.Context, eventID string, m event.Media) (string, error) {
	var old string
	err := r.db.WithinTx(ctx, func(ctx context.Context) error {
		q := r.db.q(ctx)
		err := q.QueryRowContext(ctx, `
			SELECT object_path FROM event_media WHERE event_id = $1 AND kind = $2 FOR UPDATE`,
			eventID, m.Kind).Scan(&old)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if _, err := q.ExecContext(ctx, `
			INSERT INTO event_media (event_id, kind, object_path, content_type, size_bytes, width, height, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7, now())
			ON CONFLICT (event_id, kind) DO UPDATE
			   SET object_path = EXCLUDED.object_path, content_type = EXCLUDED.content_type,
			       size_bytes = EXCLUDED.size_bytes, width = EXCLUDED.width, height = EXCLUDED.height,
			       updated_at = now()`,
			eventID, m.Kind, m.ObjectPath, m.ContentType, m.Size, m.Width, m.Height); err != nil {
			return err
		}
		if m.Kind != event.MediaBanner {
			return nil
		}
		_, err = q.ExecContext(ctx, `DELETE FROM event_banners WHERE event_id = $1`, eventID)
		return err
	})
	return old, err
}

// DeleteMedia menghapus catatan gambar (dan banner bytea lama untuk banner).
// ErrNotFound bila tidak ada yang dihapus.
func (r *CatalogRepository) DeleteMedia(ctx context.Context, eventID string, kind event.MediaKind) (string, error) {
	var old string
	err := r.db.WithinTx(ctx, func(ctx context.Context) error {
		q := r.db.q(ctx)
		err := q.QueryRowContext(ctx, `
			DELETE FROM event_media WHERE event_id = $1 AND kind = $2 RETURNING object_path`,
			eventID, kind).Scan(&old)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		found := err == nil
		if kind == event.MediaBanner {
			res, err := q.ExecContext(ctx, `DELETE FROM event_banners WHERE event_id = $1`, eventID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				found = true
			}
		}
		if !found {
			return domain.ErrNotFound
		}
		return nil
	})
	return old, err
}

func (r *CatalogRepository) GetMedia(ctx context.Context, eventID string, kind event.MediaKind) (event.Media, error) {
	m := event.Media{Kind: kind}
	err := r.db.q(ctx).QueryRowContext(ctx, `
		SELECT object_path, content_type, size_bytes, width, height, updated_at
		  FROM event_media WHERE event_id = $1 AND kind = $2`, eventID, kind).
		Scan(&m.ObjectPath, &m.ContentType, &m.Size, &m.Width, &m.Height, &m.UpdatedAt)
	return m, notFound(err)
}

func (r *CatalogRepository) GetLegacyBanner(ctx context.Context, eventID string) (event.Image, error) {
	var b event.Image
	err := r.db.q(ctx).QueryRowContext(ctx, `
		SELECT content_type, data, width, height, updated_at FROM event_banners WHERE event_id = $1`, eventID).
		Scan(&b.ContentType, &b.Data, &b.Width, &b.Height, &b.UpdatedAt)
	return b, notFound(err)
}

func (r *CatalogRepository) GetEvent(ctx context.Context, id string) (domain.Event, error) {
	e, err := scanEvent(r.db.q(ctx).QueryRowContext(ctx, `SELECT `+eventCols+` FROM events WHERE id = $1`, id))
	return e, notFound(err)
}

func (r *CatalogRepository) ListPublished(ctx context.Context, now time.Time) ([]domain.Event, error) {
	return r.listEvents(ctx, `SELECT `+eventCols+` FROM events
		WHERE status = 'PUBLISHED' AND start_at > $1 ORDER BY start_at LIMIT 100`, now)
}

// ListByOrganizer menampilkan semua event milik satu penyelenggara, apa pun statusnya.
func (r *CatalogRepository) ListByOrganizer(ctx context.Context, organizerID string) ([]domain.Event, error) {
	return r.listEvents(ctx, `SELECT `+eventCols+` FROM events
		WHERE organizer_id = $1 ORDER BY start_at DESC LIMIT 200`, organizerID)
}

func (r *CatalogRepository) listEvents(ctx context.Context, query string, args ...any) ([]domain.Event, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

const zoneCols = `id, event_id, name, type, rows, columns, price_regular, price_vip, capacity,
	held_count, sold_count, price, stage_position, stage_areas`

func scanZone(row interface{ Scan(...any) error }) (domain.Zone, error) {
	var z domain.Zone
	var areas []byte
	err := row.Scan(&z.ID, &z.EventID, &z.Name, &z.Type, &z.Rows, &z.Columns, &z.PriceRegular,
		&z.PriceVIP, &z.Capacity, &z.HeldCount, &z.SoldCount, &z.Price, &z.StagePosition, &areas)
	if err == nil && len(areas) > 0 {
		err = json.Unmarshal(areas, &z.StageAreas)
	}
	return z, err
}

func (r *CatalogRepository) GetZone(ctx context.Context, id string) (domain.Zone, error) {
	z, err := scanZone(r.db.q(ctx).QueryRowContext(ctx, `SELECT `+zoneCols+` FROM zones WHERE id = $1`, id))
	return z, notFound(err)
}

func (r *CatalogRepository) ListZones(ctx context.Context, eventID string) ([]domain.Zone, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `SELECT `+zoneCols+` FROM zones WHERE event_id = $1 ORDER BY name`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Zone
	for rows.Next() {
		z, err := scanZone(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

func (r *CatalogRepository) GetSeats(ctx context.Context, zoneID string, ids []string) ([]domain.Seat, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT id, zone_id, row_label, number, seat_class, status FROM seats
		 WHERE zone_id = $1 AND id = ANY($2)`, zoneID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Seat
	for rows.Next() {
		var s domain.Seat
		if err := rows.Scan(&s.ID, &s.ZoneID, &s.RowLabel, &s.Number, &s.Class, &s.Status); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *CatalogRepository) LockLayout(ctx context.Context, eventID string) error {
	_, err := r.db.q(ctx).ExecContext(ctx,
		`UPDATE events SET layout_locked = true WHERE id = $1 AND NOT layout_locked`, eventID)
	return err
}

func (r *CatalogRepository) IsLayoutLocked(ctx context.Context, eventID string) (bool, error) {
	var b bool
	err := r.db.q(ctx).QueryRowContext(ctx, `SELECT layout_locked FROM events WHERE id = $1`, eventID).Scan(&b)
	return b, notFound(err)
}

// capacityUsedSQL: jumlah kursi (termasuk yang diblokir) ditambah kuota zona berdiri.
const capacityUsedSQL = `
	SELECT COALESCE((SELECT sum(capacity) FROM zones WHERE event_id = $1 AND type = 'STANDING'), 0)
	     + (SELECT count(*) FROM seats s JOIN zones z ON z.id = s.zone_id WHERE z.event_id = $1)`

func (r *CatalogRepository) LockCapacity(ctx context.Context, eventID string) (*int, int, error) {
	q := r.db.q(ctx)
	var limit sql.NullInt64
	if err := q.QueryRowContext(ctx,
		`SELECT venue_capacity FROM events WHERE id = $1 FOR UPDATE`, eventID).Scan(&limit); err != nil {
		return nil, 0, notFound(err)
	}
	if !limit.Valid {
		return nil, 0, nil
	}
	var used int
	if err := q.QueryRowContext(ctx, capacityUsedSQL, eventID).Scan(&used); err != nil {
		return nil, 0, err
	}
	l := int(limit.Int64)
	return &l, used, nil
}

func (r *CatalogRepository) CapacityUsed(ctx context.Context, eventID string) (int, error) {
	var used int
	err := r.db.q(ctx).QueryRowContext(ctx, capacityUsedSQL, eventID).Scan(&used)
	return used, err
}

func (r *CatalogRepository) SeatMap(ctx context.Context, zoneID string) ([]event.SeatView, []*time.Time, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT id, row_label, number, grid_row, grid_col, seat_class, status, held_until
		  FROM seats WHERE zone_id = $1 ORDER BY grid_row, grid_col`, zoneID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var seats []event.SeatView
	var until []*time.Time
	for rows.Next() {
		var s event.SeatView
		var hu sql.NullTime
		if err := rows.Scan(&s.ID, &s.RowLabel, &s.Number, &s.GridRow, &s.GridCol, &s.Class, &s.Status, &hu); err != nil {
			return nil, nil, err
		}
		seats = append(seats, s)
		if hu.Valid {
			t := hu.Time
			until = append(until, &t)
		} else {
			until = append(until, nil)
		}
	}
	return seats, until, rows.Err()
}

func (r *CatalogRepository) InsertEvent(ctx context.Context, e domain.Event) error {
	_, err := r.db.q(ctx).ExecContext(ctx, `
		INSERT INTO events (id, organizer_id, title, venue_name, start_at, sales_start,
		                    sales_end, status, max_tickets_per_order, hold_minutes, venue_capacity)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		e.ID, e.OrganizerID, e.Title, e.VenueName, e.StartAt, e.SalesStart,
		e.SalesEnd, e.Status, e.MaxTicketsPerOrder, e.HoldMinutes, e.VenueCapacity)
	return err
}

func (r *CatalogRepository) InsertSeatedZone(ctx context.Context, z domain.Zone, seats []event.GeneratedSeat, templateID string) error {
	q := r.db.q(ctx)
	var tpl any
	if templateID != "" {
		tpl = templateID
	}
	areas := z.StageAreas
	if areas == nil {
		areas = []domain.StageArea{}
	}
	areasJSON, err := json.Marshal(areas)
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `
		INSERT INTO zones (id, event_id, name, type, rows, columns, price_regular, price_vip, copied_from_template,
		                   stage_position, stage_areas)
		VALUES ($1,$2,$3,'SEATED',$4,$5,$6,$7,$8,$9,$10)`,
		z.ID, z.EventID, z.Name, z.Rows, z.Columns, z.PriceRegular, z.PriceVIP, tpl, z.StagePosition, areasJSON); err != nil {
		return err
	}
	for _, s := range seats {
		st := domain.SeatAvailable
		if s.Blocked {
			st = domain.SeatBlocked
		}
		if _, err := q.ExecContext(ctx, `
			INSERT INTO seats (zone_id, row_label, number, grid_row, grid_col, seat_class, status)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			z.ID, s.RowLabel, s.Number, s.GridRow, s.GridCol, s.Class, st); err != nil {
			return err
		}
	}
	return nil
}

func (r *CatalogRepository) InsertStandingZone(ctx context.Context, z domain.Zone) error {
	_, err := r.db.q(ctx).ExecContext(ctx, `
		INSERT INTO zones (id, event_id, name, type, capacity, price)
		VALUES ($1,$2,$3,'STANDING',$4,$5)`, z.ID, z.EventID, z.Name, z.Capacity, z.Price)
	return err
}

func (r *CatalogRepository) SetEventStatus(ctx context.Context, id string, from []domain.EventStatus, to domain.EventStatus, reviewer string) error {
	fs := make([]string, len(from))
	for i, f := range from {
		fs[i] = string(f)
	}
	var rv any
	if reviewer != "" {
		rv = reviewer
	}
	res, err := r.db.q(ctx).ExecContext(ctx, `
		UPDATE events SET status = $2, reviewed_by = COALESCE($4, reviewed_by)
		 WHERE id = $1 AND status = ANY($3)`, id, to, fs, rv)
	return mustOne(res, err)
}

func (r *CatalogRepository) SetSeatBlocked(ctx context.Context, zoneID, seatID string, blocked bool) error {
	var res sql.Result
	var err error
	if blocked {
		res, err = r.db.q(ctx).ExecContext(ctx, `
			UPDATE seats SET status = 'BLOCKED', held_by_order = NULL, held_until = NULL
			 WHERE zone_id = $1 AND id = $2
			   AND (status = 'AVAILABLE' OR (status = 'HELD' AND held_until <= now()))`, zoneID, seatID)
	} else {
		res, err = r.db.q(ctx).ExecContext(ctx, `
			UPDATE seats SET status = 'AVAILABLE' WHERE zone_id = $1 AND id = $2 AND status = 'BLOCKED'`, zoneID, seatID)
	}
	return mustOne(res, err)
}

func (r *CatalogRepository) SaveTemplate(ctx context.Context, organizerID, name string, rows, cols int, in event.LayoutInput) (string, error) {
	cells, _ := json.Marshal(in)
	var id string
	err := r.db.q(ctx).QueryRowContext(ctx, `
		INSERT INTO layout_templates (organizer_id, name, rows, columns, cells)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`, organizerID, name, rows, cols, cells).Scan(&id)
	return id, err
}

func (r *CatalogRepository) GetTemplate(ctx context.Context, organizerID, templateID string) (event.LayoutInput, error) {
	var raw []byte
	err := r.db.q(ctx).QueryRowContext(ctx,
		`SELECT cells FROM layout_templates WHERE id = $1 AND organizer_id = $2`, templateID, organizerID).Scan(&raw)
	if err != nil {
		return event.LayoutInput{}, notFound(err)
	}
	var in event.LayoutInput
	return in, json.Unmarshal(raw, &in)
}

func (r *CatalogRepository) ListTemplates(ctx context.Context, organizerID string) ([]event.TemplateSummary, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT id, name, rows, columns, created_at FROM layout_templates
		 WHERE organizer_id = $1 ORDER BY created_at DESC`, organizerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []event.TemplateSummary{}
	for rows.Next() {
		var t event.TemplateSummary
		if err := rows.Scan(&t.ID, &t.Name, &t.Rows, &t.Columns, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// AddStaff idempoten: petugas yang sudah ditugaskan tetap dijawab berhasil
// (DO UPDATE tanpa perubahan agar baris terhitung), sedangkan email yang bukan
// akun CHECKIN_STAFF dijawab ErrNotFound.
func (r *CatalogRepository) AddStaff(ctx context.Context, eventID, staffEmail string) error {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		INSERT INTO event_staff (event_id, user_id)
		SELECT $1, id FROM users WHERE lower(email) = $2 AND role = 'CHECKIN_STAFF'
		ON CONFLICT (event_id, user_id) DO UPDATE SET assigned_at = event_staff.assigned_at`, eventID, staffEmail)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *CatalogRepository) Stats(ctx context.Context, eventID string) ([]event.ZoneStats, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT z.id, z.name, z.type,
		  CASE WHEN z.type = 'STANDING' THEN z.sold_count
		       ELSE (SELECT count(*) FROM seats s WHERE s.zone_id = z.id AND s.status = 'SOLD') END,
		  CASE WHEN z.type = 'STANDING' THEN z.held_count
		       ELSE (SELECT count(*) FROM seats s WHERE s.zone_id = z.id AND s.status = 'HELD' AND s.held_until > now()) END,
		  CASE WHEN z.type = 'STANDING' THEN z.capacity
		       ELSE (SELECT count(*) FROM seats s WHERE s.zone_id = z.id AND s.status <> 'BLOCKED') END,
		  COALESCE((SELECT sum(o.subtotal) FROM orders o WHERE o.zone_id = z.id AND o.status = 'PAID'), 0)
		FROM zones z WHERE z.event_id = $1 ORDER BY z.name`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []event.ZoneStats
	for rows.Next() {
		var s event.ZoneStats
		if err := rows.Scan(&s.ZoneID, &s.ZoneName, &s.Type, &s.Sold, &s.Held, &s.Capacity, &s.Revenue); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *CatalogRepository) Audit(ctx context.Context, actorID, action, target string, detail map[string]any) error {
	b, _ := json.Marshal(detail)
	_, err := r.db.q(ctx).ExecContext(ctx,
		`INSERT INTO audit_logs (actor_id, action, target, detail) VALUES ($1,$2,$3,$4)`, actorID, action, target, b)
	return err
}

// FinishStartedBefore: satu pernyataan sehingga perubahan status dan audit log
// commit bersama. SKIP LOCKED membuat beberapa instance yang menjalankan job
// bersamaan tidak saling menunggu, dan syarat status = 'PUBLISHED' diulang di
// UPDATE agar event yang baru saja berubah tidak ikut diubah.
func (r *CatalogRepository) FinishStartedBefore(ctx context.Context, cutoff time.Time, limit int) ([]string, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		WITH due AS (
		     SELECT id FROM events
		      WHERE status = 'PUBLISHED' AND start_at <= $1
		      ORDER BY start_at LIMIT $2
		        FOR UPDATE SKIP LOCKED),
		done AS (
		     UPDATE events e SET status = 'FINISHED'
		       FROM due WHERE e.id = due.id AND e.status = 'PUBLISHED'
		     RETURNING e.id, e.start_at)
		INSERT INTO audit_logs (actor_id, action, target, detail)
		SELECT NULL, 'event.finish', done.id::text, jsonb_build_object('startAt', done.start_at, 'otomatis', true)
		  FROM done
		RETURNING target`, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
