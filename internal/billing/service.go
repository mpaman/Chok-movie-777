package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Config struct {
	PublicKey     string // ส่งให้ frontend ใช้กับ Omise.js (tokenize บัตรใน browser)
	WebhookSecret string // base64 จาก dashboard Omise — ว่าง = ไม่ตรวจลายเซ็น (ยัง reconcile ทุกครั้ง)
	// ReturnURL = หน้าที่ Omise พาผู้ใช้กลับมาหลัง 3-D Secure — ตั้งจาก config เท่านั้น
	// ห้ามรับจาก client (ไม่งั้นกลายเป็น open redirect ผ่านโดเมนธนาคาร)
	ReturnURL string
}

type CheckoutResult struct {
	PaymentID    string `json:"paymentId"`
	Status       string `json:"status"`
	AuthorizeURI string `json:"authorizeUri,omitempty"`
	QRImageURL   string `json:"qrImageUrl,omitempty"`
}

type PublicConfig struct {
	Provider  string `json:"provider"`
	PublicKey string `json:"publicKey"`
}

type Me struct {
	Subscription *Subscription `json:"subscription"`
	Entitlements []Entitlement `json:"entitlements"`
	Payments     []Payment     `json:"payments"`
}

type Service struct {
	repo     *Repo
	provider Provider
	cfg      Config
}

func NewService(repo *Repo, provider Provider, cfg Config) *Service {
	return &Service{repo: repo, provider: provider, cfg: cfg}
}

func (s *Service) PublicConfig() PublicConfig {
	return PublicConfig{Provider: s.provider.Name(), PublicKey: s.cfg.PublicKey}
}

func (s *Service) Plans(ctx context.Context) ([]Plan, error) { return s.repo.ActivePlans(ctx) }

// Checkout สร้าง charge — ราคามาจาก DB เท่านั้น client ส่งได้แค่รหัสแพ็ก
func (s *Service) Checkout(ctx context.Context, userID, planCode, method, cardToken string) (CheckoutResult, error) {
	if method != "card" && method != "promptpay" {
		return CheckoutResult{}, fmt.Errorf("%w: วิธีจ่ายต้องเป็น card หรือ promptpay", httpx.ErrBadRequest)
	}
	if method == "card" && !strings.HasPrefix(cardToken, "tokn_") && s.provider.Name() != "mock" {
		return CheckoutResult{}, fmt.Errorf("%w: ข้อมูลบัตรไม่ครบ", httpx.ErrBadRequest)
	}
	plan, err := s.repo.PlanByCode(ctx, planCode)
	if err != nil {
		return CheckoutResult{}, err
	}

	paymentID, err := s.repo.CreatePayment(ctx, userID, plan, s.provider.Name(), method)
	if err != nil {
		return CheckoutResult{}, err
	}

	charge, err := s.provider.CreateCharge(ctx, ChargeRequest{
		AmountCents: plan.PriceCents, Currency: plan.Currency, Method: method, CardToken: cardToken,
		ReturnURI:   s.cfg.ReturnURL + "?payment=" + paymentID,
		Description: "ANIWAKU " + plan.Name, PaymentID: paymentID,
	})
	if err != nil {
		slog.Error("สร้าง charge ไม่สำเร็จ", "payment", paymentID, "err", err)
		_ = s.repo.MarkFailed(ctx, paymentID, "สร้างรายการชำระเงินไม่สำเร็จ")
		return CheckoutResult{}, fmt.Errorf("%w: ชำระเงินไม่สำเร็จ ลองใหม่อีกครั้ง", httpx.ErrBadRequest)
	}
	if err := s.repo.AttachCharge(ctx, paymentID, charge.ID); err != nil {
		return CheckoutResult{}, err
	}
	// บัตรที่ไม่ต้อง 3DS สำเร็จทันที — ให้สิทธิ์เลยไม่ต้องรอ webhook
	if err := s.repo.ApplyChargeResult(ctx, paymentID, charge); err != nil {
		return CheckoutResult{}, err
	}

	p, err := s.repo.PaymentForUser(ctx, userID, paymentID)
	if err != nil {
		return CheckoutResult{}, err
	}
	return CheckoutResult{
		PaymentID: paymentID, Status: p.Status,
		AuthorizeURI: charge.AuthorizeURI, QRImageURL: charge.QRImageURL,
	}, nil
}

// Payment คืนสถานะล่าสุด — ถ้ายัง PENDING จะถาม provider ให้ (ใช้แทน webhook ตอน dev ได้)
func (s *Service) Payment(ctx context.Context, userID, paymentID string) (Payment, error) {
	p, err := s.repo.PaymentForUser(ctx, userID, paymentID)
	if err != nil {
		return p, err
	}
	if p.Status != "PENDING" || p.ChargeID == nil {
		return p, nil
	}
	if err := s.reconcile(ctx, p); err != nil {
		// provider ล่มชั่วคราว — คืนสถานะเดิมไป ให้ browser ถามใหม่รอบหน้า
		slog.Warn("reconcile ไม่สำเร็จ", "payment", p.ID, "err", err)
		return p, nil
	}
	return s.repo.PaymentForUser(ctx, userID, paymentID)
}

func (s *Service) reconcile(ctx context.Context, p Payment) error {
	charge, err := s.provider.GetCharge(ctx, *p.ChargeID)
	if err != nil {
		return err
	}
	return s.repo.ApplyChargeResult(ctx, p.ID, charge)
}

func (s *Service) Me(ctx context.Context, userID string) (Me, error) {
	sub, err := s.repo.SubscriptionForUser(ctx, userID)
	if err != nil {
		return Me{}, err
	}
	ents, err := s.repo.ActiveEntitlements(ctx, userID)
	if err != nil {
		return Me{}, err
	}
	pays, err := s.repo.PaymentsForUser(ctx, userID, 20)
	if err != nil {
		return Me{}, err
	}
	return Me{Subscription: sub, Entitlements: ents, Payments: pays}, nil
}

// ─────────────────────── Webhook ───────────────────────

var ErrBadSignature = errors.New("bad webhook signature")

type omiseEvent struct {
	Object string `json:"object"`
	ID     string `json:"id"`
	Key    string `json:"key"`
	Data   struct {
		Object string `json:"object"`
		ID     string `json:"id"`
	} `json:"data"`
}

// HandleOmiseWebhook — ไม่เชื่อ data ใน payload: เอาแค่ charge id ไปดึงสถานะจริงจาก Omise
func (s *Service) HandleOmiseWebhook(ctx context.Context, body []byte, signature, timestamp string) error {
	if s.cfg.WebhookSecret != "" {
		if err := VerifyOmiseSignature(s.cfg.WebhookSecret, signature, timestamp, body, time.Now()); err != nil {
			slog.Warn("webhook ลายเซ็นไม่ผ่าน", "err", err)
			return ErrBadSignature
		}
	}

	var ev omiseEvent
	if err := json.Unmarshal(body, &ev); err != nil || ev.ID == "" {
		return fmt.Errorf("%w: payload ผิดรูป", httpx.ErrBadRequest)
	}
	done, err := s.repo.RecordEvent(ctx, "omise", ev.ID, ev.Key, body)
	if err != nil {
		return err
	}
	if done {
		return nil // ยิงซ้ำ — ทำสำเร็จไปแล้ว
	}

	procErr := s.processEvent(ctx, ev)
	s.repo.FinishEvent(ctx, "omise", ev.ID, procErr)
	return procErr
}

func (s *Service) processEvent(ctx context.Context, ev omiseEvent) error {
	if ev.Data.Object != "charge" || !strings.HasPrefix(ev.Key, "charge.") {
		return nil // event อื่นไม่เกี่ยว (refund/transfer ฯลฯ) — เก็บไว้เฉยๆ
	}
	p, err := s.repo.PaymentByCharge(ctx, "omise", ev.Data.ID)
	if errors.Is(err, httpx.ErrNotFound) {
		return nil // charge ที่ไม่ได้มาจากระบบนี้
	}
	if err != nil {
		return err
	}
	if p.Status != "PENDING" {
		return nil
	}
	return s.reconcile(ctx, p)
}
