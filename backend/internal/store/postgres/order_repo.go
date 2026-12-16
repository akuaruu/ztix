package postgres

import (
	"context"
	"database/sql"
	"time"

	"ztix/internal/domain"
	"ztix/internal/order"
)

type OrderRepository struct{ db *DB }

func NewOrderRepository(db *DB) *OrderRepository { return &OrderRepository{db: db} }

func (r *OrderRepository) Insert(ctx context.Context, o domain.Order) error {
	q := r.db.q(ctx)
	_, err := q.ExecContext(ctx, `
		INSERT INTO orders (id, code, buyer_id, event_id, zone_id, zone_type, status, quantity,
		                    subtotal, service_fee, total, hold_expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		o.ID, o.Code, o.BuyerID, o.EventID, o.ZoneID, o.ZoneType, o.Status, len(o.Items),
		o.Subtotal, o.ServiceFee, o.Total, o.HoldExpiresAt, o.CreatedAt)
	if err != nil {
		return err
	}
	for _, it := range o.Items {
		var seat any
		if it.SeatID != "" {
			seat = it.SeatID
		}
		if _, err := q.ExecContext(ctx,
			`INSERT INTO order_items (id, order_id, seat_id, price) VALUES ($1,$2,$3,$4)`,
			it.ID, o.ID, seat, it.Price); err != nil {
			return err
		}
	}
	return nil
}

const orderCols = `id, code, buyer_id, event_id, zone_id, zone_type, status, subtotal, service_fee,
	total, buyer_name, buyer_email, buyer_phone, hold_expires_at, created_at`

func (r *OrderRepository) get(ctx context.Context, id string, forUpdate bool) (domain.Order, error) {
	query := `SELECT ` + orderCols + ` FROM orders WHERE id = $1`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var o domain.Order
	err := r.db.q(ctx).QueryRowContext(ctx, query, id).Scan(
		&o.ID, &o.Code, &o.BuyerID, &o.EventID, &o.ZoneID, &o.ZoneType, &o.Status, &o.Subtotal,
		&o.ServiceFee, &o.Total, &o.BuyerName, &o.BuyerEmail, &o.BuyerPhone, &o.HoldExpiresAt, &o.CreatedAt)
	if err != nil {
		return o, notFound(err)
	}
	rows, err := r.db.q(ctx).QueryContext(ctx,
		`SELECT id, order_id, seat_id, price FROM order_items WHERE order_id = $1 ORDER BY id`, id)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	for rows.Next() {
		var it domain.OrderItem
		var seat sql.NullString
		if err := rows.Scan(&it.ID, &it.OrderID, &seat, &it.Price); err != nil {
			return o, err
		}
		it.SeatID = seat.String
		o.Items = append(o.Items, it)
	}
	return o, rows.Err()
}

func (r *OrderRepository) Get(ctx context.Context, id string) (domain.Order, error) {
	return r.get(ctx, id, false)
}

func (r *OrderRepository) GetForUpdate(ctx context.Context, id string) (domain.Order, error) {
	return r.get(ctx, id, true)
}

func (r *OrderRepository) UpdateStatus(ctx context.Context, id string, to domain.OrderStatus) error {
	res, err := r.db.q(ctx).ExecContext(ctx,
		`UPDATE orders SET status = $2, updated_at = now() WHERE id = $1`, id, to)
	return mustOne(res, err)
}

func (r *OrderRepository) SetBuyerContact(ctx context.Context, id string, c order.Contact) error {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		UPDATE orders SET buyer_name = $2, buyer_email = $3, buyer_phone = $4, updated_at = now()
		 WHERE id = $1 AND status = 'AWAITING_PAYMENT'`, id, c.Name, c.Email, c.Phone)
	return mustOne(res, err)
}

// ClaimIdempotencyKey memakai ON CONFLICT DO NOTHING. Bila request lain dengan
// kunci yang sama belum commit, INSERT ini menunggu; setelah request itu commit,
// INSERT tidak menyisipkan apa pun dan fungsi mengembalikan false. Bila request
// itu rollback (misalnya hold gagal), INSERT ini berhasil.
func (r *OrderRepository) ClaimIdempotencyKey(ctx context.Context, buyerID, key, requestHash, orderID string) (bool, error) {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		INSERT INTO order_idempotency_keys (buyer_id, idem_key, request_hash, order_id)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (buyer_id, idem_key) DO NOTHING`, buyerID, key, requestHash, orderID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *OrderRepository) FindIdempotencyKey(ctx context.Context, buyerID, key string) (string, string, error) {
	var orderID, hash string
	err := r.db.q(ctx).QueryRowContext(ctx, `
		SELECT order_id, request_hash FROM order_idempotency_keys
		 WHERE buyer_id = $1 AND idem_key = $2`, buyerID, key).Scan(&orderID, &hash)
	return orderID, hash, notFound(err)
}

func (r *OrderRepository) FindExpired(ctx context.Context, now time.Time, limit int) ([]string, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT id FROM orders
		 WHERE status = 'AWAITING_PAYMENT' AND hold_expires_at <= $1
		 ORDER BY hold_expires_at LIMIT $2`, now, limit)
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
