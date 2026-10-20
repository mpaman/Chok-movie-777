package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func newTestOmise(t *testing.T, h http.HandlerFunc) *Omise {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	o := NewOmise("skey_test_x")
	o.baseURL = srv.URL
	return o
}

func TestOmiseCreatePromptPayCharge(t *testing.T) {
	o := newTestOmise(t, func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "skey_test_x" || pass != "" {
			t.Errorf("basic auth ผิด: %q %q %v", user, pass, ok)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("amount") != "9900" || r.Form.Get("currency") != "thb" ||
			r.Form.Get("source[type]") != "promptpay" || r.Form.Get("metadata[payment_id]") != "pay-1" {
			t.Errorf("form ผิด: %v", r.Form)
		}
		if r.Form.Get("card") != "" {
			t.Error("promptpay ห้ามส่ง card")
		}
		_, _ = w.Write([]byte(`{"object":"charge","id":"chrg_test_abc","status":"pending","amount":9900,"currency":"thb",
			"source":{"scannable_code":{"image":{"download_uri":"https://api.omise.co/qr.png"}}}}`))
	})

	c, err := o.CreateCharge(context.Background(), ChargeRequest{
		AmountCents: 9900, Currency: "THB", Method: "promptpay", PaymentID: "pay-1", ReturnURI: "http://x/r",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != "chrg_test_abc" || c.Status != ChargePending || c.Currency != "THB" ||
		c.QRImageURL != "https://api.omise.co/qr.png" || c.AmountCents != 9900 {
		t.Fatalf("แปลงผิด: %+v", c)
	}
}

func TestOmiseErrorObject(t *testing.T) {
	o := newTestOmise(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"object":"error","code":"invalid_card","message":"card was declined"}`))
	})
	_, err := o.CreateCharge(context.Background(), ChargeRequest{
		AmountCents: 9900, Currency: "THB", Method: "card", CardToken: "tokn_test_1",
	})
	if err == nil {
		t.Fatal("ควร error")
	}
}

func TestOmiseRejectsBadInput(t *testing.T) {
	o := newTestOmise(t, func(_ http.ResponseWriter, _ *http.Request) { t.Error("ไม่ควรยิงออกไป") })
	if _, err := o.GetCharge(context.Background(), "../customers"); err == nil {
		t.Error("charge id แปลกต้องโดนปฏิเสธ")
	}
	if _, err := o.CreateCharge(context.Background(), ChargeRequest{Method: "card", CardToken: "4242424242424242"}); err == nil {
		t.Error("เลขบัตรดิบต้องโดนปฏิเสธ (ต้องเป็น token)")
	}
	if _, err := o.CreateCharge(context.Background(), ChargeRequest{Method: "bitcoin"}); err == nil {
		t.Error("วิธีจ่ายแปลกต้องโดนปฏิเสธ")
	}
}

func sign(t *testing.T, secret []byte, ts string, body []byte) string {
	t.Helper()
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(ts + "."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

func TestVerifyOmiseSignature(t *testing.T) {
	secret := []byte("super-secret-key")
	secretB64 := base64.StdEncoding.EncodeToString(secret)
	body := []byte(`{"id":"evnt_test_1"}`)
	now := time.Unix(1_800_000_000, 0)
	ts := strconv.FormatInt(now.Unix(), 10)
	good := sign(t, secret, ts, body)

	tests := []struct {
		name    string
		sig, ts string
		body    []byte
		now     time.Time
		wantErr bool
	}{
		{"ถูกต้อง", good, ts, body, now, false},
		{"ช่วงหมุน secret มี 2 ค่า", "deadbeef," + good, ts, body, now, false},
		{"body ถูกแก้", good, ts, []byte(`{"id":"evnt_test_2"}`), now, true},
		{"ลายเซ็นมั่ว", "zz", ts, body, now, true},
		{"เก่าเกิน 5 นาที (replay)", good, ts, body, now.Add(6 * time.Minute), true},
		{"ไม่มี timestamp", good, "", body, now, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := VerifyOmiseSignature(secretB64, tt.sig, tt.ts, tt.body, tt.now)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestMockProvider(t *testing.T) {
	m := NewMock()
	ctx := context.Background()

	card, _ := m.CreateCharge(ctx, ChargeRequest{Method: "card", AmountCents: 100, Currency: "THB"})
	if card.Status != ChargeSuccessful {
		t.Fatalf("บัตรใน mock ต้องสำเร็จทันที: %s", card.Status)
	}

	pp, _ := m.CreateCharge(ctx, ChargeRequest{Method: "promptpay", AmountCents: 100, Currency: "THB"})
	if pp.Status != ChargePending {
		t.Fatalf("promptpay ต้อง pending ก่อน: %s", pp.Status)
	}
	got, _ := m.GetCharge(ctx, pp.ID)
	if got.Status != ChargeSuccessful {
		t.Fatalf("ถามสถานะแล้วต้องสำเร็จ: %s", got.Status)
	}
	unknown, _ := m.GetCharge(ctx, "chrg_mock_gone")
	if unknown.Status != ChargeExpired {
		t.Fatalf("id ที่ไม่รู้จักต้อง expired: %s", unknown.Status)
	}
}
