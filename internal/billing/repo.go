package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Plan struct {
	ID           string   `json:"-"`
	Code         string   `json:"code"`
	Name         string   `json:"name"`
	PriceCents   int      `json:"priceCents"`
	Currency     string   `json:"currency"`
	Interval     string   `json:"interval"`
	Entitlements []string `json:"entitlements"`
}

type Payment struct {
	ID             string    `json:"id"`
	UserID         string    `json:"-"`
	PlanCode       string    `json:"planCode"`
	PlanName       string    `json:"planName"`
	Provider       string    `json:"provider"`
	ChargeID       *string   `json:"-"`
	Method         string    `json:"method"`
	AmountCents    int       `json:"amountCents"`
	Currency       string    `json:"currency"`
	Status         string    `json:"status"`
	FailureMessage *string   `json:"failureMessage"`
	CreatedAt      time.Time `json:"createdAt"`
}

type Subscription struct {
	PlanCode         string    `json:"planCode"`
	PlanName         string    `json:"planName"`
	CurrentPeriodEnd time.Time `json:"currentPeriodEnd"`
	Active           bool      `json:"active"`
}

type Entitlement struct {
	Feature   string     `json:"feature"`
	ExpiresAt *time.Time `json:"expiresAt"`
	Source    string     `json:"source"`
}

type Repo struct{ db *pgxpool.Pool }

func NewRepo(db *pgxpool.Pool) *Repo { return &Repo{db: db} }

const planCols = `id::text, code, name, price_cents, currency, COALESCE(interval, ''), features`

func scanPlan(row pgx.Row) (Plan, error) {
	var p Plan
	var features []byte
	if err := row.Scan(&p.ID, &p.Code, &p.Name, &p.PriceCents, &p.Currency, &p.Interval, &features); err != nil {
		return p, err
	}
	var f struct {
		Entitlements []string `json:"entitlements"`
	}
	if err := json.Unmarshal(features, &f); err != nil {
		return p, fmt.Errorf("features ของแพ็ก %s ผิดรูป: %w", p.Code, err)
	}
	p.Entitlements = f.Entitlements
	if p.Entitlements == nil {
		p.Entitlements = []string{}
	}
	return p, nil
}

// ActivePlans = แพ็กที่ขายได้ (ราคา > 0 และมีรอบเวลา) เรียงถูกไปแพง
func (r *Repo) ActivePlans(ctx context.Context) ([]Plan, error) {
	rows, err := r.db.Query(ctx, `SELECT `+planCols+` FROM plans
WHERE is_active AND price_cents > 0 AND interval IS NOT NULL ORDER BY price_cents`)
	if err != nil {
		return nil, fmt.Errorf("อ่านแพ็ก: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Plan, error) { return scanPlan(row) })
}

func (r *Repo) PlanByCode(ctx context.Context, code string) (Plan, error) {
	p, err := scanPlan(r.db.QueryRow(ctx, `SELECT `+planCols+` FROM plans
WHERE code = $1 AND is_active AND price_cents > 0 AND interval IS NOT NULL`, code))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, fmt.Errorf("%w: ไม่พบแพ็กนี้", httpx.ErrNotFound)
	}
	return p, err
}

// ─────────────────────── Payments ───────────────────────

func (r *Repo) CreatePayment(ctx context.Context, userID string, plan Plan, provider, method string) (string, error) {
	var id string
	err := r.db.QueryRow(ctx, `
INSERT INTO payments (user_id, plan_id, provider, method, amount_cents, currency)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING id::text`,
		userID, plan.ID, provider, method, plan.PriceCents, plan.Currency).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("สร้างรายการจ่ายเงิน: %w", err)
	}
	return id, nil
}

func (r *Repo) AttachCharge(ctx context.Context, paymentID, chargeID string) error {
	_, err := r.db.Exec(ctx, `UPDATE payments SET provider_charge_id = $2, updated_at = now() WHERE id = $1`, paymentID, chargeID)
	if err != nil {
		return fmt.Errorf("ผูก charge: %w", err)
	}
	return nil
}

func (r *Repo) MarkFailed(ctx context.Context, paymentID, msg string) error {
	_, err := r.db.Exec(ctx, `
UPDATE payments SET status = 'FAILED', failure_message = $2, updated_at = now()
WHERE id = $1 AND status = 'PENDING'`, paymentID, msg)
	return err
}

const paymentSelect = `
SELECT p.id::text, p.user_id::text, pl.code, pl.name, p.provider, p.provider_charge_id, p.method,
       p.amount_cents, p.currency, p.status, p.failure_message, p.created_at
FROM payments p JOIN plans pl ON pl.id = p.plan_id `

func scanPayment(row pgx.Row) (Payment, error) {
	var p Payment
	err := row.Scan(&p.ID, &p.UserID, &p.PlanCode, &p.PlanName, &p.Provider, &p.ChargeID, &p.Method,
		&p.AmountCents, &p.Currency, &p.Status, &p.FailureMessage, &p.CreatedAt)
	return p, err
}

// PaymentForUser — ของคนอื่นตอบ NotFound (ไม่บอกว่ามี id นี้อยู่)
func (r *Repo) PaymentForUser(ctx context.Context, userID, paymentID string) (Payment, error) {
	p, err := scanPayment(r.db.QueryRow(ctx, paymentSelect+`WHERE p.id = $1 AND p.user_id = $2`, paymentID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, httpx.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "22P02" { // uuid ผิดรูป
		return p, httpx.ErrNotFound
	}
	return p, err
}

func (r *Repo) PaymentByCharge(ctx context.Context, provider, chargeID string) (Payment, error) {
	p, err := scanPayment(r.db.QueryRow(ctx, paymentSelect+`WHERE p.provider = $1 AND p.provider_charge_id = $2`, provider, chargeID))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, httpx.ErrNotFound
	}
	return p, err
}

func (r *Repo) PaymentsForUser(ctx context.Context, userID string, limit int) ([]Payment, error) {
	rows, err := r.db.Query(ctx, paymentSelect+`WHERE p.user_id = $1 ORDER BY p.created_at DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("อ่านประวัติการจ่าย: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Payment, error) { return scanPayment(row) })
}

// ApplyChargeResult อัปเดตสถานะจาก charge ที่ "ดึงมาจาก provider แล้ว" และให้สิทธิ์ถ้าสำเร็จ
//
// webhook กับ polling ของ browser อาจมาพร้อมกัน → ล็อกแถว payment (FOR UPDATE)
// แล้วเช็ค fulfilled_at — ให้สิทธิ์ได้ครั้งเดียวต่อ payment เสมอ
func (r *Repo) ApplyChargeResult(ctx context.Context, paymentID string, c Charge) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op ถ้า commit แล้ว

	var (
		userID, planID, status, provider string
		amount                 int
		currency               string
		fulfilled              *time.Time
	)
	err = tx.QueryRow(ctx, `
SELECT user_id::text, plan_id::text, status, provider, amount_cents, currency, fulfilled_at
FROM payments WHERE id = $1 FOR UPDATE`, paymentID).
		Scan(&userID, &planID, &status, &provider, &amount, &currency, &fulfilled)
	if err != nil {
		return fmt.Errorf("ล็อกรายการจ่าย: %w", err)
	}
	if fulfilled != nil || status != "PENDING" {
		return nil // จบไปแล้ว (อีกทางหนึ่งทำก่อน)
	}

	switch c.Status {
	case ChargePending:
		return nil
	case ChargeSuccessful:
		// ยอด/สกุลเงินต้องตรงกับที่เราตั้ง — กันกรณี charge id ถูกสลับมาจากรายการอื่น
		if c.AmountCents != amount || c.Currency != currency {
			_, err := tx.Exec(ctx, `UPDATE payments SET status='FAILED', failure_message=$2, updated_at=now() WHERE id=$1`,
				paymentID, "ยอดเงินไม่ตรงกับแพ็ก — ติดต่อผู้ดูแล")
			if err != nil {
				return err
			}
			if err := tx.Commit(ctx); err != nil {
				return err
			}
			return fmt.Errorf("charge %s ยอดไม่ตรง: ได้ %d %s ต้องการ %d %s", c.ID, c.AmountCents, c.Currency, amount, currency)
		}
		if err := grantPlan(ctx, tx, userID, planID, paymentID, provider); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
UPDATE payments SET status='SUCCESSFUL', fulfilled_at=now(), updated_at=now() WHERE id=$1`, paymentID); err != nil {
			return err
		}
	default:
		newStatus := "FAILED"
		if c.Status == ChargeExpired {
			newStatus = "EXPIRED"
		}
		msg := c.FailureMessage
		if msg == "" {
			msg = string(c.Status)
		}
		if _, err := tx.Exec(ctx, `
UPDATE payments SET status=$2, failure_message=$3, updated_at=now() WHERE id=$1`, paymentID, newStatus, msg); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// grantPlan ต่ออายุสมาชิก: เริ่มนับจากวันหมดเดิมถ้ายังไม่หมด ไม่งั้นนับจากตอนนี้
// แล้ว sync entitlements ตาม features ของแพ็ก (cache ไว้ให้ playback เช็คด้วย query เดียว)
func grantPlan(ctx context.Context, tx pgx.Tx, userID, planID, paymentID, provider string) error {
	var subID string
	var periodEnd time.Time
	err := tx.QueryRow(ctx, `
WITH p AS (
  SELECT id, CASE interval WHEN 'YEAR' THEN interval '1 year' ELSE interval '1 month' END AS step
  FROM plans WHERE id = $2
)
INSERT INTO subscriptions (user_id, plan_id, provider, provider_sub_id, status, current_period_end)
SELECT $1, p.id, $3, $4, 'ACTIVE', now() + p.step FROM p
ON CONFLICT (user_id) DO UPDATE SET
  plan_id            = EXCLUDED.plan_id,
  provider           = EXCLUDED.provider,
  status             = 'ACTIVE',
  current_period_end = GREATEST(subscriptions.current_period_end, now())
                       + (SELECT step FROM p),
  updated_at         = now()
RETURNING id::text, current_period_end`, userID, planID, provider, "user:"+userID).Scan(&subID, &periodEnd)
	if err != nil {
		return fmt.Errorf("ต่ออายุสมาชิก: %w", err)
	}

	// expires_at เดิมเป็น NULL (ให้ถาวรโดย admin) → คง NULL ไว้ ไม่ย่อสิทธิ์ลง
	_, err = tx.Exec(ctx, `
INSERT INTO entitlements (user_id, feature, expires_at, source)
SELECT $1, f, $2, $3
FROM plans, jsonb_array_elements_text(features->'entitlements') AS f
WHERE plans.id = $4
ON CONFLICT (user_id, feature) DO UPDATE SET
  expires_at = CASE WHEN entitlements.expires_at IS NULL THEN NULL
                    ELSE GREATEST(entitlements.expires_at, EXCLUDED.expires_at) END,
  source     = CASE WHEN entitlements.expires_at IS NULL THEN entitlements.source ELSE EXCLUDED.source END`,
		userID, periodEnd, "payment:"+paymentID, planID)
	if err != nil {
		return fmt.Errorf("ให้สิทธิ์: %w", err)
	}
	return nil
}

// ─────────────────────── Subscription / entitlements ───────────────────────

func (r *Repo) SubscriptionForUser(ctx context.Context, userID string) (*Subscription, error) {
	var s Subscription
	err := r.db.QueryRow(ctx, `
SELECT pl.code, pl.name, s.current_period_end, (s.status = 'ACTIVE' AND s.current_period_end > now())
FROM subscriptions s JOIN plans pl ON pl.id = s.plan_id WHERE s.user_id = $1`, userID).
		Scan(&s.PlanCode, &s.PlanName, &s.CurrentPeriodEnd, &s.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("อ่านสมาชิก: %w", err)
	}
	return &s, nil
}

// ActiveEntitlements = สิทธิ์ที่ยังไม่หมดอายุ
func (r *Repo) ActiveEntitlements(ctx context.Context, userID string) ([]Entitlement, error) {
	rows, err := r.db.Query(ctx, `
SELECT feature, expires_at, source FROM entitlements
WHERE user_id = $1 AND (expires_at IS NULL OR expires_at > now()) ORDER BY feature`, userID)
	if err != nil {
		return nil, fmt.Errorf("อ่านสิทธิ์: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Entitlement])
}

// RecordEvent เก็บ webhook ไว้ตรวจย้อนหลัง — คืน true ถ้า event นี้ "ประมวลผลสำเร็จไปแล้ว"
// event ที่เคยมาแต่ล้ม (error_message มีค่า) จะได้ false → ประมวลผลใหม่ (ApplyChargeResult idempotent)
func (r *Repo) RecordEvent(ctx context.Context, provider, eventID, eventType string, payload []byte) (bool, error) {
	var done bool
	err := r.db.QueryRow(ctx, `
INSERT INTO payment_events (provider, provider_event_id, event_type, payload)
VALUES ($1, $2, $3, $4)
ON CONFLICT (provider, provider_event_id) DO UPDATE SET event_type = EXCLUDED.event_type
RETURNING (processed_at IS NOT NULL AND error_message IS NULL)`,
		provider, eventID, eventType, payload).Scan(&done)
	if err != nil {
		return false, fmt.Errorf("บันทึก webhook: %w", err)
	}
	return done, nil
}

func (r *Repo) FinishEvent(ctx context.Context, provider, eventID string, procErr error) {
	var msg *string
	if procErr != nil {
		s := procErr.Error()
		msg = &s
	}
	_, _ = r.db.Exec(ctx, `
UPDATE payment_events SET processed_at = now(), error_message = $3
WHERE provider = $1 AND provider_event_id = $2`, provider, eventID, msg)
}
