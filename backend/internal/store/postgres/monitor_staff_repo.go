package postgres

import (
	"context"
	"database/sql"
	"encoding/json"

	"ztix/internal/domain"
	"ztix/internal/monitor"
	"ztix/internal/staff"
)

func eventOrganizer(ctx context.Context, db *DB, eventID string) (string, error) {
	var id string
	err := db.q(ctx).QueryRowContext(ctx, `SELECT organizer_id FROM events WHERE id = $1`, eventID).Scan(&id)
	return id, notFound(err)
}

// ---------- Monitor (monitor.Repository) ----------

// MonitorRepository mengimplementasikan monitor.Repository (hanya baca).
type MonitorRepository struct{ db *DB }

func NewMonitorRepository(db *DB) *MonitorRepository { return &MonitorRepository{db: db} }

func (r *MonitorRepository) EventOrganizer(ctx context.Context, eventID string) (string, error) {
	return eventOrganizer(ctx, r.db, eventID)
}

// nullable mengubah string kosong menjadi NULL untuk filter opsional.
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// orderScopeFrom dan orderScopeWhere dipakai bersama oleh daftar dan hitungan,
// sehingga angka di chip filter selalu sesuai dengan isi daftar. Parameter:
// $1 pembeli, $2 penyelenggara, $3 event, $4 kata pencarian. Pencarian memakai
// strpos agar karakter % dan _ dari pengguna tidak dianggap wildcard.
const orderScopeFrom = `
	  FROM orders o
	  JOIN events e ON e.id = o.event_id
	  JOIN users u ON u.id = o.buyer_id`

const orderScopeWhere = `
	 WHERE ($1::uuid IS NULL OR o.buyer_id = $1::uuid)
	   AND ($2::uuid IS NULL OR e.organizer_id = $2::uuid)
	   AND ($3::uuid IS NULL OR o.event_id = $3::uuid)
	   AND ($4::text IS NULL
	        OR strpos(lower(o.code), lower($4::text)) > 0
	        OR strpos(lower(COALESCE(NULLIF(o.buyer_name, ''), u.name)), lower($4::text)) > 0
	        OR strpos(lower(COALESCE(NULLIF(o.buyer_email, ''), u.email)), lower($4::text)) > 0)`

// scopeArgs menolak scope tanpa pemilik; tanpa itu query membaca order semua orang.
func scopeArgs(s monitor.OrderScope) ([]any, error) {
	if (s.BuyerID == "") == (s.OrganizerID == "") {
		return nil, domain.ErrForbidden
	}
	return []any{nullable(s.BuyerID), nullable(s.OrganizerID), nullable(s.EventID), nullable(s.Query)}, nil
}

func (r *MonitorRepository) CountByStatus(ctx context.Context, s monitor.OrderScope) (map[domain.OrderStatus]int, error) {
	args, err := scopeArgs(s)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.q(ctx).QueryContext(ctx, `SELECT o.status, count(*)`+orderScopeFrom+orderScopeWhere+`
		 GROUP BY o.status`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[domain.OrderStatus]int{}
	for rows.Next() {
		var st domain.OrderStatus
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

// PaidSummary tidak memakai kata pencarian, agar pendapatan tidak ikut berubah
// saat Event Partner mencari satu pembeli.
func (r *MonitorRepository) PaidSummary(ctx context.Context, s monitor.OrderScope) (monitor.PartnerSummary, error) {
	s.Query = ""
	args, err := scopeArgs(s)
	if err != nil {
		return monitor.PartnerSummary{}, err
	}
	var out monitor.PartnerSummary
	err = r.db.q(ctx).QueryRowContext(ctx, `SELECT COALESCE(sum(o.subtotal), 0), COALESCE(sum(o.quantity), 0)`+
		orderScopeFrom+orderScopeWhere+` AND o.status = 'PAID'`, args...).Scan(&out.Revenue, &out.TicketsSold)
	return out, err
}

// ListOrders: satu halaman order, menunggu pembayaran dulu lalu yang terbaru.
// Label kursi diambil sebagai JSON agar tidak bergantung pada dukungan tipe
// array di driver.
func (r *MonitorRepository) ListOrders(ctx context.Context, f monitor.OrderFilter) ([]monitor.OrderSummary, error) {
	args, err := scopeArgs(f.OrderScope)
	if err != nil {
		return nil, err
	}
	var statuses any
	if len(f.Statuses) > 0 {
		ss := make([]string, len(f.Statuses))
		for i, s := range f.Statuses {
			ss[i] = string(s)
		}
		statuses = ss
	}
	args = append(args, statuses, f.Limit, f.Offset)
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT o.id, o.code, o.status, o.event_id, e.title, e.start_at, z.name, o.zone_type, o.quantity,
		       COALESCE((SELECT json_agg(s.row_label || s.number::text ORDER BY s.grid_row, s.grid_col)
		                   FROM order_items oi JOIN seats s ON s.id = oi.seat_id
		                  WHERE oi.order_id = o.id), '[]'::json),
		       o.subtotal, o.service_fee, o.total, COALESCE(p.method, ''), o.created_at, o.hold_expires_at,
		       p.paid_at, o.updated_at,
		       COALESCE(NULLIF(o.buyer_name, ''), u.name), COALESCE(NULLIF(o.buyer_email, ''), u.email)`+
		orderScopeFrom+`
		  JOIN zones z ON z.id = o.zone_id
		  LEFT JOIN LATERAL (
		       SELECT method, paid_at FROM payments
		        WHERE order_id = o.id AND ready ORDER BY created_at DESC LIMIT 1) p ON true`+
		orderScopeWhere+`
		   AND ($5::text[] IS NULL OR o.status = ANY($5::text[]))
		 ORDER BY (o.status = 'AWAITING_PAYMENT') DESC, o.created_at DESC, o.id DESC
		 LIMIT $6 OFFSET $7`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []monitor.OrderSummary{}
	for rows.Next() {
		var o monitor.OrderSummary
		var labels []byte
		var paidAt sql.NullTime
		if err := rows.Scan(&o.ID, &o.Code, &o.Status, &o.EventID, &o.EventTitle, &o.EventStartAt, &o.ZoneName,
			&o.ZoneType, &o.Quantity, &labels, &o.Subtotal, &o.ServiceFee, &o.Total, &o.Method, &o.CreatedAt,
			&o.HoldExpiresAt, &paidAt, &o.UpdatedAt, &o.BuyerName, &o.BuyerEmail); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(labels, &o.SeatLabels); err != nil {
			return nil, err
		}
		if o.SeatLabels == nil {
			o.SeatLabels = []string{}
		}
		if paidAt.Valid {
			t := paidAt.Time
			o.PaidAt = &t
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (r *MonitorRepository) TicketCounts(ctx context.Context, eventID string) (int, int, error) {
	var total, used int
	err := r.db.q(ctx).QueryRowContext(ctx, `
		SELECT count(*) FILTER (WHERE status IN ('ACTIVE','USED')),
		       count(*) FILTER (WHERE status = 'USED')
		  FROM tickets WHERE event_id = $1`, eventID).Scan(&total, &used)
	return total, used, err
}

// EachTicket membaca tiket terbit satu per satu agar ekspor besar tidak
// dimuat utuh ke memori. Waktu bayar diambil dari pembayaran yang lunas.
func (r *MonitorRepository) EachTicket(ctx context.Context, eventID string, limit int, fn func(monitor.TicketExportRow) error) error {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT o.code, COALESCE(NULLIF(o.buyer_name, ''), u.name), COALESCE(NULLIF(o.buyer_email, ''), u.email),
		       t.zone_name, t.seat_label, COALESCE(s.seat_class, ''), oi.price, t.status,
		       (SELECT max(p.paid_at) FROM payments p WHERE p.order_id = o.id), t.checked_in_at
		  FROM tickets t
		  JOIN orders o ON o.id = t.order_id
		  JOIN users u ON u.id = o.buyer_id
		  JOIN order_items oi ON oi.id = t.order_item_id
		  LEFT JOIN seats s ON s.id = oi.seat_id
		 WHERE t.event_id = $1 AND t.status IN ('ACTIVE','USED')
		 ORDER BY o.code, t.zone_name, s.grid_row NULLS LAST, s.grid_col NULLS LAST, t.id
		 LIMIT $2`, eventID, limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var t monitor.TicketExportRow
		var paid, checked sql.NullTime
		if err := rows.Scan(&t.OrderCode, &t.BuyerName, &t.BuyerEmail, &t.ZoneName, &t.SeatLabel, &t.SeatClass,
			&t.Price, &t.Status, &paid, &checked); err != nil {
			return err
		}
		if paid.Valid {
			v := paid.Time
			t.PaidAt = &v
		}
		if checked.Valid {
			v := checked.Time
			t.CheckedInAt = &v
		}
		if err := fn(t); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ListCheckInLogs: zona, kursi, dan kode order hanya ada bila log punya
// ticket_id, yaitu untuk VALID dan ALREADY_USED.
func (r *MonitorRepository) ListCheckInLogs(ctx context.Context, eventID string, limit int) ([]monitor.CheckInLog, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT l.id, l.created_at, l.outcome, u.name,
		       COALESCE(t.zone_name, ''), COALESCE(t.seat_label, ''), COALESCE(o.code, '')
		  FROM checkin_logs l
		  JOIN users u ON u.id = l.staff_id
		  LEFT JOIN tickets t ON t.id = l.ticket_id
		  LEFT JOIN orders o ON o.id = t.order_id
		 WHERE l.event_id = $1
		 ORDER BY l.created_at DESC
		 LIMIT $2`, eventID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []monitor.CheckInLog{}
	for rows.Next() {
		var l monitor.CheckInLog
		if err := rows.Scan(&l.ID, &l.At, &l.Outcome, &l.StaffName, &l.ZoneName, &l.SeatLabel, &l.OrderCode); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---------- Petugas (staff.Repository) ----------

type StaffRepository struct{ db *DB }

func NewStaffRepository(db *DB) *StaffRepository { return &StaffRepository{db: db} }

func (r *StaffRepository) EventOrganizer(ctx context.Context, eventID string) (string, error) {
	return eventOrganizer(ctx, r.db, eventID)
}

const memberSelect = `
	SELECT u.id, u.name, u.email, es.assigned_at,
	       (SELECT count(*) FROM checkin_logs l WHERE l.event_id = es.event_id AND l.staff_id = u.id),
	       (SELECT max(l.created_at) FROM checkin_logs l WHERE l.event_id = es.event_id AND l.staff_id = u.id)
	  FROM event_staff es JOIN users u ON u.id = es.user_id`

func scanMember(row interface{ Scan(...any) error }) (staff.Member, error) {
	var m staff.Member
	var last sql.NullTime
	if err := row.Scan(&m.ID, &m.Name, &m.Email, &m.AssignedAt, &m.ScanCount, &last); err != nil {
		return staff.Member{}, err
	}
	if last.Valid {
		t := last.Time
		m.LastScanAt = &t
	}
	return m, nil
}

func (r *StaffRepository) ListMembers(ctx context.Context, eventID string) ([]staff.Member, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, memberSelect+`
		 WHERE es.event_id = $1 ORDER BY es.assigned_at, u.name`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []staff.Member{}
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *StaffRepository) GetMember(ctx context.Context, eventID, userID string) (staff.Member, error) {
	m, err := scanMember(r.db.q(ctx).QueryRowContext(ctx, memberSelect+`
		 WHERE es.event_id = $1 AND es.user_id = $2`, eventID, userID))
	return m, notFound(err)
}

// CreateStaffUser menyimpan akun dengan role tetap CHECKIN_STAFF. Role tidak
// diambil dari u.Role agar repository ini tidak bisa dipakai membuat role lain.
func (r *StaffRepository) CreateStaffUser(ctx context.Context, u domain.User, createdBy string) error {
	_, err := r.db.q(ctx).ExecContext(ctx, `
		INSERT INTO users (id, name, email, role, password_hash, verified, created_by)
		VALUES ($1,$2,$3,'CHECKIN_STAFF',$4,true,$5)`,
		u.ID, u.Name, u.Email, u.PasswordHash, createdBy)
	if err != nil && isUniqueViolation(err) {
		return domain.ErrEmailTaken
	}
	return err
}

func (r *StaffRepository) Assign(ctx context.Context, eventID, userID, assignedBy string) error {
	_, err := r.db.q(ctx).ExecContext(ctx, `
		INSERT INTO event_staff (event_id, user_id, assigned_by) VALUES ($1,$2,$3)
		ON CONFLICT (event_id, user_id) DO NOTHING`, eventID, userID, assignedBy)
	return err
}

func (r *StaffRepository) Unassign(ctx context.Context, eventID, userID string) error {
	res, err := r.db.q(ctx).ExecContext(ctx,
		`DELETE FROM event_staff WHERE event_id = $1 AND user_id = $2`, eventID, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *StaffRepository) CountAssignments(ctx context.Context, userID string) (int, error) {
	var n int
	err := r.db.q(ctx).QueryRowContext(ctx, `SELECT count(*) FROM event_staff WHERE user_id = $1`, userID).Scan(&n)
	return n, err
}

// DeleteUserSessions hanya menyentuh akun CHECKIN_STAFF, sehingga salah ID
// tidak bisa mengeluarkan pengguna dengan role lain.
func (r *StaffRepository) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := r.db.q(ctx).ExecContext(ctx, `
		DELETE FROM sessions WHERE user_id = $1
		   AND EXISTS (SELECT 1 FROM users WHERE id = $1 AND role = 'CHECKIN_STAFF')`, userID)
	return err
}

func (r *StaffRepository) ListAssignedEvents(ctx context.Context, userID string) ([]staff.AssignedEvent, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT e.id, e.title, e.venue_name, e.start_at, e.status
		  FROM event_staff es JOIN events e ON e.id = es.event_id
		 WHERE es.user_id = $1 AND e.status = 'PUBLISHED'
		 ORDER BY e.start_at LIMIT 100`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []staff.AssignedEvent{}
	for rows.Next() {
		var e staff.AssignedEvent
		if err := rows.Scan(&e.ID, &e.Title, &e.VenueName, &e.StartAt, &e.Status); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Audit mencatat ekspor data pembeli (FR-16, 05-standar-keamanan).
func (r *MonitorRepository) Audit(ctx context.Context, actorID, action, target string, detail map[string]any) error {
	b, _ := json.Marshal(detail)
	_, err := r.db.q(ctx).ExecContext(ctx,
		`INSERT INTO audit_logs (actor_id, action, target, detail) VALUES ($1,$2,$3,$4)`, actorID, action, target, b)
	return err
}

func (r *StaffRepository) Audit(ctx context.Context, actorID, action, target string, detail map[string]any) error {
	b, _ := json.Marshal(detail)
	_, err := r.db.q(ctx).ExecContext(ctx,
		`INSERT INTO audit_logs (actor_id, action, target, detail) VALUES ($1,$2,$3,$4)`, actorID, action, target, b)
	return err
}
