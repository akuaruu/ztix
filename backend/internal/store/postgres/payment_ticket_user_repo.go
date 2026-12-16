package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"ztix/internal/domain"
	"ztix/internal/ticket"
)

// ---------- Payment (payment.Repository) ----------

type PaymentRepository struct{ db *DB }

func NewPaymentRepository(db *DB) *PaymentRepository { return &PaymentRepository{db: db} }

// Reserve memakai ON CONFLICT terhadap index unik parsial payments_one_pending_idx.
// Reservasi serentak untuk order yang sama menunggu yang pertama commit, lalu
// tidak menyisipkan apa pun.
func (r *PaymentRepository) Reserve(ctx context.Context, p domain.Payment) (bool, error) {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		INSERT INTO payments (id, order_id, method, amount, status, expires_at, ready)
		VALUES ($1,$2,$3,$4,'PENDING',$5,false)
		ON CONFLICT (order_id) WHERE status = 'PENDING' DO NOTHING`,
		p.ID, p.OrderID, p.Method, p.Amount, p.ExpiresAt)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *PaymentRepository) Complete(ctx context.Context, p domain.Payment) error {
	ins, err := json.Marshal(p.Instruction)
	if err != nil {
		return err
	}
	res, err := r.db.q(ctx).ExecContext(ctx, `
		UPDATE payments SET gateway_ref = $2, instruction = $3, expires_at = $4, ready = true
		 WHERE id = $1 AND status = 'PENDING' AND NOT ready`,
		p.ID, p.GatewayRef, ins, p.ExpiresAt)
	return mustOne(res, err)
}

func (r *PaymentRepository) Discard(ctx context.Context, paymentID string) error {
	_, err := r.db.q(ctx).ExecContext(ctx,
		`DELETE FROM payments WHERE id = $1 AND NOT ready`, paymentID)
	return err
}

func (r *PaymentRepository) DiscardStale(ctx context.Context, orderID string, age time.Duration) (bool, error) {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		DELETE FROM payments
		 WHERE order_id = $1 AND status = 'PENDING' AND NOT ready
		   AND created_at < now() - make_interval(secs => $2)`, orderID, age.Seconds())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (r *PaymentRepository) PendingByOrder(ctx context.Context, orderID string) (domain.Payment, error) {
	var p domain.Payment
	var ins []byte
	err := r.db.q(ctx).QueryRowContext(ctx, `
		SELECT id, order_id, method, gateway_ref, amount, status, instruction, expires_at, ready
		  FROM payments WHERE order_id = $1 AND status = 'PENDING'
		 ORDER BY created_at DESC LIMIT 1`, orderID).
		Scan(&p.ID, &p.OrderID, &p.Method, &p.GatewayRef, &p.Amount, &p.Status, &ins, &p.ExpiresAt, &p.Ready)
	if err != nil {
		return domain.Payment{}, notFound(err)
	}
	return p, json.Unmarshal(ins, &p.Instruction)
}

func (r *PaymentRepository) OrderRefByCode(ctx context.Context, code string) (string, int64, error) {
	var id string
	var total int64
	err := r.db.q(ctx).QueryRowContext(ctx, `SELECT id, total FROM orders WHERE code = $1`, code).Scan(&id, &total)
	return id, total, notFound(err)
}

func (r *PaymentRepository) UpdateLatestStatus(ctx context.Context, orderID string, st domain.PaymentStatus, paidAt *time.Time) error {
	_, err := r.db.q(ctx).ExecContext(ctx, `
		UPDATE payments SET status = $2, paid_at = COALESCE($3, paid_at)
		 WHERE id = (SELECT id FROM payments WHERE order_id = $1 AND ready ORDER BY created_at DESC LIMIT 1)`,
		orderID, st, paidAt)
	return err
}

func (r *PaymentRepository) LogNotification(ctx context.Context, code, status string, valid bool, payload []byte) error {
	if !json.Valid(payload) {
		payload = []byte(`{}`)
	}
	_, err := r.db.q(ctx).ExecContext(ctx, `
		INSERT INTO payment_notifications (order_code, transaction_status, signature_valid, payload)
		VALUES ($1,$2,$3,$4)`, code, status, valid, payload)
	return err
}

// LatestInstruction dipakai halaman checkout untuk menampilkan ulang instruksi bayar.
func (r *PaymentRepository) LatestInstruction(ctx context.Context, orderID string) (domain.PaymentInstruction, error) {
	var raw []byte
	err := r.db.q(ctx).QueryRowContext(ctx, `
		SELECT instruction FROM payments WHERE order_id = $1 AND ready
		 ORDER BY created_at DESC LIMIT 1`, orderID).Scan(&raw)
	if err != nil {
		return domain.PaymentInstruction{}, notFound(err)
	}
	var ins domain.PaymentInstruction
	return ins, json.Unmarshal(raw, &ins)
}

// ---------- Ticket (ticket.Repository, ticket.CheckInRepository) ----------

type TicketRepository struct{ db *DB }

func NewTicketRepository(db *DB) *TicketRepository { return &TicketRepository{db: db} }

func (r *TicketRepository) OrderLabels(ctx context.Context, o domain.Order) (string, map[string]string, error) {
	var zoneName string
	if err := r.db.q(ctx).QueryRowContext(ctx, `SELECT name FROM zones WHERE id = $1`, o.ZoneID).Scan(&zoneName); err != nil {
		return "", nil, notFound(err)
	}
	labels := map[string]string{}
	ids := o.SeatIDs()
	if len(ids) == 0 {
		return zoneName, labels, nil
	}
	rows, err := r.db.q(ctx).QueryContext(ctx,
		`SELECT id, row_label || number::text FROM seats WHERE id = ANY($1)`, ids)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, label string
		if err := rows.Scan(&id, &label); err != nil {
			return "", nil, err
		}
		labels[id] = label
	}
	return zoneName, labels, rows.Err()
}

func (r *TicketRepository) SaveAll(ctx context.Context, ts []domain.Ticket) error {
	for _, t := range ts {
		if _, err := r.db.q(ctx).ExecContext(ctx, `
			INSERT INTO tickets (id, order_item_id, order_id, event_id, zone_name, seat_label, qr_token, status, issued_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			t.ID, t.OrderItemID, t.OrderID, t.EventID, t.ZoneName, t.SeatLabel, t.QRToken, t.Status, t.IssuedAt); err != nil {
			return err
		}
	}
	return nil
}

func (r *TicketRepository) ListByBuyer(ctx context.Context, buyerID string) ([]domain.Ticket, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT t.id, t.order_item_id, t.order_id, t.event_id, t.zone_name, t.seat_label, t.qr_token,
		       t.status, t.issued_at, t.checked_in_at
		  FROM tickets t JOIN orders o ON o.id = t.order_id
		 WHERE o.buyer_id = $1 ORDER BY t.issued_at DESC`, buyerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Ticket
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func scanTicket(row interface{ Scan(...any) error }) (domain.Ticket, error) {
	var t domain.Ticket
	var ci sql.NullTime
	err := row.Scan(&t.ID, &t.OrderItemID, &t.OrderID, &t.EventID, &t.ZoneName, &t.SeatLabel, &t.QRToken,
		&t.Status, &t.IssuedAt, &ci)
	if ci.Valid {
		t.CheckedInAt = &ci.Time
	}
	return t, err
}

func (r *TicketRepository) IsStaffOfEvent(ctx context.Context, staffID, eventID string) (bool, error) {
	var ok bool
	err := r.db.q(ctx).QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM event_staff WHERE user_id = $1 AND event_id = $2)`, staffID, eventID).Scan(&ok)
	return ok, err
}

// UseTicket: satu UPDATE bersyarat sehingga dua scan bersamaan tidak sama-sama lolos (FR-14).
func (r *TicketRepository) UseTicket(ctx context.Context, token, eventID, staffID string) (domain.Ticket, error) {
	var t domain.Ticket
	err := r.db.WithinTx(ctx, func(ctx context.Context) error {
		row := r.db.q(ctx).QueryRowContext(ctx, `
			UPDATE tickets SET status = 'USED', checked_in_at = now()
			 WHERE qr_token = $1 AND event_id = $2 AND status = 'ACTIVE'
			RETURNING id, order_item_id, order_id, event_id, zone_name, seat_label, qr_token, status, issued_at, checked_in_at`,
			token, eventID)
		var err error
		if t, err = scanTicket(row); err != nil {
			return notFound(err)
		}
		_, err = r.db.q(ctx).ExecContext(ctx, `INSERT INTO check_ins (ticket_id, staff_id) VALUES ($1,$2)`, t.ID, staffID)
		return err
	})
	return t, err
}

// LogScan mencatat satu pindaian (migrasi 0003). Token QR tidak disimpan.
func (r *TicketRepository) LogScan(ctx context.Context, s ticket.ScanLog) error {
	var ticketID any
	if s.TicketID != "" {
		ticketID = s.TicketID
	}
	_, err := r.db.q(ctx).ExecContext(ctx, `
		INSERT INTO checkin_logs (event_id, ticket_id, staff_id, outcome) VALUES ($1,$2,$3,$4)`,
		s.EventID, ticketID, s.StaffID, s.Outcome)
	return err
}

func (r *TicketRepository) FindByToken(ctx context.Context, token string) (domain.Ticket, error) {
	t, err := scanTicket(r.db.q(ctx).QueryRowContext(ctx, `
		SELECT id, order_item_id, order_id, event_id, zone_name, seat_label, qr_token, status, issued_at, checked_in_at
		  FROM tickets WHERE qr_token = $1`, token))
	return t, notFound(err)
}

// ---------- User dan session (auth.Repository) ----------

type UserRepository struct{ db *DB }

func NewUserRepository(db *DB) *UserRepository { return &UserRepository{db: db} }

func (r *UserRepository) CreateUser(ctx context.Context, u domain.User) error {
	_, err := r.db.q(ctx).ExecContext(ctx, `
		INSERT INTO users (id, name, email, phone, role, password_hash, verified, google_subject)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		u.ID, u.Name, u.Email, u.Phone, u.Role, u.PasswordHash, u.Verified, u.GoogleSubject)
	if err != nil && isUniqueViolation(err) {
		return domain.ErrEmailTaken
	}
	return err
}

// isUniqueViolation mengenali SQLSTATE 23505 tanpa meng-import paket driver.
func isUniqueViolation(err error) bool {
	var s interface{ SQLState() string }
	if errors.As(err, &s) {
		return s.SQLState() == "23505"
	}
	return strings.Contains(err.Error(), "23505")
}

func scanUser(row interface{ Scan(...any) error }) (domain.User, error) {
	var u domain.User
	err := row.Scan(&u.ID, &u.Name, &u.Email, &u.Phone, &u.Role, &u.PasswordHash, &u.Verified, &u.CreatedAt, &u.GoogleSubject)
	return u, notFound(err)
}

func (r *UserRepository) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	return scanUser(r.db.q(ctx).QueryRowContext(ctx,
		`SELECT id, name, email, phone, role, password_hash, verified, created_at, google_subject FROM users WHERE lower(email) = $1`, email))
}

func (r *UserRepository) GetUserByGoogleSubject(ctx context.Context, subject string) (domain.User, error) {
	return scanUser(r.db.q(ctx).QueryRowContext(ctx,
		`SELECT id, name, email, phone, role, password_hash, verified, created_at, google_subject FROM users WHERE google_subject = $1`, subject))
}

func (r *UserRepository) SetGoogleSubject(ctx context.Context, userID, subject string) error {
	result, err := r.db.q(ctx).ExecContext(ctx,
		`UPDATE users SET google_subject = $1 WHERE id = $2 AND role = 'BUYER' AND google_subject = ''`,
		subject, userID)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.ErrEmailTaken
		}
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return domain.ErrEmailTaken
	}
	return nil
}

func (r *UserRepository) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	return scanUser(r.db.q(ctx).QueryRowContext(ctx,
		`SELECT id, name, email, phone, role, password_hash, verified, created_at, google_subject FROM users WHERE id = $1`, id))
}

func (r *UserRepository) CreateSession(ctx context.Context, tokenHash []byte, userID, csrf string, exp time.Time) error {
	_, err := r.db.q(ctx).ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, csrf_token, expires_at) VALUES ($1,$2,$3,$4)`,
		tokenHash, userID, csrf, exp)
	return err
}

func (r *UserRepository) GetSession(ctx context.Context, tokenHash []byte) (string, string, time.Time, error) {
	var uid, csrf string
	var exp time.Time
	err := r.db.q(ctx).QueryRowContext(ctx,
		`SELECT user_id, csrf_token, expires_at FROM sessions WHERE token_hash = $1`, tokenHash).Scan(&uid, &csrf, &exp)
	return uid, csrf, exp, notFound(err)
}

func (r *UserRepository) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := r.db.q(ctx).ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}

// DeleteExpiredSessions dipanggil berkala untuk membersihkan session lama.
func (r *UserRepository) DeleteExpiredSessions(ctx context.Context) error {
	_, err := r.db.q(ctx).ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < now()`)
	return err
}

// CreateStaffOrAdmin hanya dipakai oleh perintah seed/CLI, tidak diekspos lewat HTTP.
func (r *UserRepository) CreateStaffOrAdmin(ctx context.Context, u domain.User) error {
	return r.CreateUser(ctx, u)
}

// VerifyOrganizer dipanggil admin (FR-02).
func (r *UserRepository) VerifyOrganizer(ctx context.Context, adminID, organizerID string) error {
	return r.db.WithinTx(ctx, func(ctx context.Context) error {
		res, err := r.db.q(ctx).ExecContext(ctx,
			`UPDATE users SET verified = true WHERE id = $1 AND role = 'ORGANIZER'`, organizerID)
		if err := mustOne(res, err); err != nil {
			return err
		}
		_, err = r.db.q(ctx).ExecContext(ctx,
			`INSERT INTO audit_logs (actor_id, action, target) VALUES ($1, 'organizer.verify', $2)`, adminID, organizerID)
		return err
	})
}
