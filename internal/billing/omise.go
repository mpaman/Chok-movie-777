package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const omiseAPI = "https://api.omise.co"

// chargeIDPattern ตามเอกสาร Omise — กันยัด path แปลกๆ ตอน GET /charges/{id}
var chargeIDPattern = regexp.MustCompile(`^chrg(_test)?_[0-9a-z]+$`)

// Omise คุยกับ Charges API ด้วย secret key (basic auth: key เป็น username, password ว่าง)
type Omise struct {
	secretKey string
	baseURL   string
	client    *http.Client
}

func NewOmise(secretKey string) *Omise {
	return &Omise{secretKey: secretKey, baseURL: omiseAPI, client: &http.Client{Timeout: 30 * time.Second}}
}

func (o *Omise) Name() string { return "omise" }

func (o *Omise) CreateCharge(ctx context.Context, req ChargeRequest) (Charge, error) {
	form := url.Values{}
	form.Set("amount", strconv.Itoa(req.AmountCents))
	form.Set("currency", strings.ToLower(req.Currency))
	form.Set("description", req.Description)
	form.Set("return_uri", req.ReturnURI)
	form.Set("metadata[payment_id]", req.PaymentID)

	switch req.Method {
	case "card":
		if !strings.HasPrefix(req.CardToken, "tokn_") {
			return Charge{}, errors.New("card token ไม่ถูกต้อง")
		}
		form.Set("card", req.CardToken)
	case "promptpay":
		// สร้าง source + charge ในคำขอเดียว (ทำฝั่ง server ได้ตามเอกสาร PromptPay)
		form.Set("source[type]", "promptpay")
		// QR อายุ 15 นาที — ผู้ใช้ไม่ควรค้างหน้าจ่ายนานกว่านี้ และกัน charge ค้างสะสม
		form.Set("expires_at", time.Now().Add(15*time.Minute).UTC().Format(time.RFC3339))
	default:
		return Charge{}, fmt.Errorf("ไม่รองรับวิธีจ่าย %q", req.Method)
	}

	return o.do(ctx, http.MethodPost, "/charges", strings.NewReader(form.Encode()))
}

func (o *Omise) GetCharge(ctx context.Context, id string) (Charge, error) {
	if !chargeIDPattern.MatchString(id) {
		return Charge{}, fmt.Errorf("charge id ไม่ถูกต้อง: %q", id)
	}
	return o.do(ctx, http.MethodGet, "/charges/"+id, nil)
}

// omiseCharge = เฉพาะ field ที่ใช้จาก response ของ Omise
type omiseCharge struct {
	Object         string `json:"object"`
	ID             string `json:"id"`
	Status         string `json:"status"`
	Amount         int    `json:"amount"`
	Currency       string `json:"currency"`
	AuthorizeURI   string `json:"authorize_uri"`
	FailureMessage string `json:"failure_message"`
	Message        string `json:"message"` // มีเมื่อ object = "error"
	Code           string `json:"code"`
	Source         *struct {
		ScannableCode *struct {
			Image *struct {
				DownloadURI string `json:"download_uri"`
			} `json:"image"`
		} `json:"scannable_code"`
	} `json:"source"`
}

func (o *Omise) do(ctx context.Context, method, path string, body io.Reader) (Charge, error) {
	req, err := http.NewRequestWithContext(ctx, method, o.baseURL+path, body)
	if err != nil {
		return Charge{}, err
	}
	req.SetBasicAuth(o.secretKey, "")
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	res, err := o.client.Do(req)
	if err != nil {
		return Charge{}, fmt.Errorf("เรียก Omise ไม่สำเร็จ: %w", err)
	}
	defer res.Body.Close()

	var oc omiseCharge
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&oc); err != nil {
		return Charge{}, fmt.Errorf("อ่านคำตอบ Omise ไม่ได้ (HTTP %d): %w", res.StatusCode, err)
	}
	if oc.Object == "error" || res.StatusCode >= 400 {
		// ไม่ส่ง message ดิบของ Omise ให้ผู้ใช้ — log ฝั่ง server แทน (อาจมีข้อมูลภายใน)
		return Charge{}, fmt.Errorf("omise ตอบ error %s (HTTP %d): %s", oc.Code, res.StatusCode, oc.Message)
	}
	return oc.toCharge(), nil
}

func (oc omiseCharge) toCharge() Charge {
	c := Charge{
		ID: oc.ID, Status: ChargeStatus(oc.Status), AmountCents: oc.Amount,
		Currency: strings.ToUpper(oc.Currency), AuthorizeURI: oc.AuthorizeURI,
		FailureMessage: oc.FailureMessage,
	}
	if oc.Source != nil && oc.Source.ScannableCode != nil && oc.Source.ScannableCode.Image != nil {
		c.QRImageURL = oc.Source.ScannableCode.Image.DownloadURI
	}
	return c
}

// ─────────────────────── Webhook signature ───────────────────────

// webhookTolerance — ปฏิเสธ webhook เก่ากว่านี้ (กัน replay)
const webhookTolerance = 5 * time.Minute

// VerifyOmiseSignature ตามเอกสาร Omise:
// HMAC-SHA256( base64decode(secret), timestamp + "." + rawBody ) → hex
// header Omise-Signature อาจมี 2 ค่าคั่น comma ช่วงหมุน secret
func VerifyOmiseSignature(secretB64, signatureHeader, timestampHeader string, body []byte, now time.Time) error {
	key, err := base64.StdEncoding.DecodeString(secretB64)
	if err != nil {
		return fmt.Errorf("webhook secret ไม่ใช่ base64: %w", err)
	}
	ts, err := strconv.ParseInt(timestampHeader, 10, 64)
	if err != nil {
		return errors.New("ไม่มี/รูปแบบ timestamp ผิด")
	}
	if d := now.Sub(time.Unix(ts, 0)); d > webhookTolerance || d < -webhookTolerance {
		return errors.New("timestamp เกินช่วงที่ยอมรับ")
	}

	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(timestampHeader + "."))
	mac.Write(body)
	expected := mac.Sum(nil)

	for _, sig := range strings.Split(signatureHeader, ",") {
		got, err := hex.DecodeString(strings.TrimSpace(sig))
		if err == nil && hmac.Equal(got, expected) {
			return nil
		}
	}
	return errors.New("ลายเซ็นไม่ตรง")
}
