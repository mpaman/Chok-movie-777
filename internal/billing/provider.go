// Package billing — ซื้อแพ็กสมาชิกแบบจ่ายครั้งเดียวต่อช่วงเวลา (Phase 4)
//
// ทำไมไม่ใช่ recurring: PromptPay ตัดเงินซ้ำอัตโนมัติไม่ได้ → ผู้ใช้ซื้อครั้งละเดือน/ปี
// และระบบต่ออายุจาก "วันหมดเดิม" ถ้ายังไม่หมด
//
// สถานะของการจ่ายเงินไม่เชื่อ payload จาก client หรือ webhook เด็ดขาด —
// ดึง charge จาก provider ด้วย secret key ทุกครั้งก่อนให้สิทธิ์ (reconcile)
package billing

import "context"

// ChargeStatus ใช้ค่าเดียวกับ Omise
type ChargeStatus string

const (
	ChargePending    ChargeStatus = "pending"
	ChargeSuccessful ChargeStatus = "successful"
	ChargeFailed     ChargeStatus = "failed"
	ChargeExpired    ChargeStatus = "expired"
	ChargeReversed   ChargeStatus = "reversed"
)

type ChargeRequest struct {
	AmountCents int
	Currency    string
	Method      string // card | promptpay
	CardToken   string // tokn_... จาก Omise.js (ฝั่ง browser) — server ไม่เคยเห็นเลขบัตร
	ReturnURI   string
	Description string
	PaymentID   string // ใส่ใน metadata ไว้ไล่ย้อนจาก dashboard ของ Omise
}

type Charge struct {
	ID             string
	Status         ChargeStatus
	AmountCents    int
	Currency       string
	AuthorizeURI   string // 3-D Secure — ต้อง redirect ผู้ใช้ไป
	QRImageURL     string // PromptPay
	FailureMessage string
}

// Provider แยก Omise ออกจาก logic ธุรกิจ — dev ใช้ mock ได้โดยไม่ต้องมี key
type Provider interface {
	Name() string
	CreateCharge(ctx context.Context, req ChargeRequest) (Charge, error)
	GetCharge(ctx context.Context, id string) (Charge, error)
}
