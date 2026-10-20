package billing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
)

// Mock = ผู้ให้บริการจำลองสำหรับ dev (ไม่มี OMISE_SECRET_KEY)
//
//   - card      → สำเร็จทันที
//   - promptpay → pending ตอนสร้าง แล้วกลายเป็นสำเร็จตอนถูกถามสถานะครั้งแรก (จำลอง "สแกนจ่ายแล้ว")
//
// main.go ไม่ยอมใช้ตัวนี้ใน production
type Mock struct {
	mu      sync.Mutex
	charges map[string]Charge
}

func NewMock() *Mock { return &Mock{charges: map[string]Charge{}} }

func (m *Mock) Name() string { return "mock" }

func (m *Mock) CreateCharge(_ context.Context, req ChargeRequest) (Charge, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return Charge{}, err
	}
	c := Charge{
		ID: "chrg_mock_" + hex.EncodeToString(buf), AmountCents: req.AmountCents, Currency: req.Currency,
	}
	switch req.Method {
	case "card":
		c.Status = ChargeSuccessful
	case "promptpay":
		c.Status = ChargePending
	default:
		return Charge{}, fmt.Errorf("ไม่รองรับวิธีจ่าย %q", req.Method)
	}

	m.mu.Lock()
	m.charges[c.ID] = c
	m.mu.Unlock()
	return c, nil
}

func (m *Mock) GetCharge(_ context.Context, id string) (Charge, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.charges[id]
	if !ok {
		// server restart แล้ว map หาย — ถือว่าหมดอายุ
		return Charge{ID: id, Status: ChargeExpired}, nil
	}
	if c.Status == ChargePending {
		c.Status = ChargeSuccessful
		m.charges[id] = c
	}
	return c, nil
}
