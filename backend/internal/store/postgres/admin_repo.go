package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"ztix/internal/admin"
	"ztix/internal/domain"
)

// AdminRepository mengimplementasikan admin.Repository.
type AdminRepository struct{ db *DB }

func NewAdminRepository(db *DB) *AdminRepository { return &AdminRepository{db: db} }

func (r *AdminRepository) ListOrganizers(ctx context.Context, verified bool) ([]admin.OrganizerSummary, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT id, name, email, phone, organization_name, verified, created_at
		  FROM users WHERE role = 'ORGANIZER' AND verified = $1
		 ORDER BY created_at LIMIT 200`, verified)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []admin.OrganizerSummary{}
	for rows.Next() {
		var o admin.OrganizerSummary
		if err := rows.Scan(&o.ID, &o.Name, &o.Email, &o.Phone, &o.OrganizationName, &o.Verified, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (r *AdminRepository) ListEventsByStatus(ctx context.Context, status domain.EventStatus) ([]admin.EventSummary, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT e.id, e.title, e.venue_name, u.name, e.start_at, e.sales_start, e.sales_end, e.status,
		       (SELECT count(*) FROM zones z WHERE z.event_id = e.id)
		  FROM events e JOIN users u ON u.id = e.organizer_id
		 WHERE e.status = $1
		 ORDER BY e.sales_start LIMIT 200`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []admin.EventSummary{}
	for rows.Next() {
		var e admin.EventSummary
		if err := rows.Scan(&e.ID, &e.Title, &e.VenueName, &e.OrganizerName, &e.StartAt,
			&e.SalesStart, &e.SalesEnd, &e.Status, &e.ZoneCount); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ListOrdersByStatus: NEEDS_REFUND diurutkan dari yang paling lama menunggu,
// REFUNDED dari yang paling baru direfund.
func (r *AdminRepository) ListOrdersByStatus(ctx context.Context, status domain.OrderStatus) ([]admin.RefundOrder, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT o.id, o.code, o.status, e.title, z.name, o.buyer_name, o.buyer_email, o.buyer_phone, o.total,
		       COALESCE(p.gateway_ref, ''), p.paid_at, o.updated_at, o.refund_ref, o.refunded_at
		  FROM orders o
		  JOIN events e ON e.id = o.event_id
		  JOIN zones z ON z.id = o.zone_id
		  LEFT JOIN LATERAL (
		       SELECT gateway_ref, paid_at FROM payments
		        WHERE order_id = o.id AND ready ORDER BY created_at DESC LIMIT 1) p ON true
		 WHERE o.status = $1
		 ORDER BY o.refunded_at DESC NULLS LAST, o.updated_at
		 LIMIT 200`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []admin.RefundOrder{}
	for rows.Next() {
		var o admin.RefundOrder
		var paidAt, refundedAt *time.Time
		if err := rows.Scan(&o.ID, &o.Code, &o.Status, &o.EventTitle, &o.ZoneName, &o.BuyerName, &o.BuyerEmail,
			&o.BuyerPhone, &o.Total, &o.GatewayRef, &paidAt, &o.UpdatedAt, &o.RefundRef, &refundedAt); err != nil {
			return nil, err
		}
		o.PaidAt, o.RefundedAt = paidAt, refundedAt
		out = append(out, o)
	}
	return out, rows.Err()
}

// GetOrderStatusForUpdate mengunci baris order sebelum statusnya diubah
// (aturan 4). ID yang tidak ada dijawab ErrNotFound.
func (r *AdminRepository) GetOrderStatusForUpdate(ctx context.Context, orderID string) (domain.OrderStatus, error) {
	var st domain.OrderStatus
	err := r.db.q(ctx).QueryRowContext(ctx, `SELECT status FROM orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&st)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	return st, err
}

// MarkOrderRefunded: UPDATE bersyarat, hasilnya dicek lewat jumlah baris (aturan 2).
func (r *AdminRepository) MarkOrderRefunded(ctx context.Context, orderID, ref string, at time.Time) (bool, error) {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		UPDATE orders SET status = 'REFUNDED', refund_ref = $2, refunded_at = $3, updated_at = now()
		 WHERE id = $1 AND status = 'NEEDS_REFUND'`, orderID, ref, at)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *AdminRepository) Audit(ctx context.Context, actorID, action, target string, detail map[string]any) error {
	b, _ := json.Marshal(detail)
	_, err := r.db.q(ctx).ExecContext(ctx,
		`INSERT INTO audit_logs (actor_id, action, target, detail) VALUES ($1,$2,$3,$4)`, actorID, action, target, b)
	return err
}
