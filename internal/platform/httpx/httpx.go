// Package httpx รวม helper สำหรับ HTTP layer — response envelope, error handling, middleware
//
// ทุก response ใช้ envelope เดียวกันหมด เพื่อให้ frontend เขียน error handling ที่เดียว:
//
//	{ "data": ..., "error": null }
//	{ "data": null, "error": { "code": "NOT_FOUND", "message": "..." } }
package httpx

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
)

// ─────────────────────── Response envelope ───────────────────────

type Envelope struct {
	Data  any        `json:"data"`
	Error *ErrorBody `json:"error"`
	Meta  *Meta      `json:"meta,omitempty"`
}

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Meta struct {
	Page    int  `json:"page"`
	Limit   int  `json:"limit"`
	Total   int  `json:"total"`
	HasMore bool `json:"hasMore"`
}

// ─────────────────────── Domain errors ───────────────────────
// handler แปลง error พวกนี้เป็น HTTP status ที่ถูกต้อง
// service layer จึงไม่ต้องรู้จัก HTTP เลย

var (
	ErrNotFound     = errors.New("not found")
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrBadRequest   = errors.New("bad request")
	ErrConflict     = errors.New("conflict")
)

func JSON(w http.ResponseWriter, status int, payload Envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Error("เขียน JSON response ไม่สำเร็จ", "err", err)
	}
}

func OK(w http.ResponseWriter, data any) {
	JSON(w, http.StatusOK, Envelope{Data: data})
}

func OKList(w http.ResponseWriter, data any, meta Meta) {
	JSON(w, http.StatusOK, Envelope{Data: data, Meta: &meta})
}

// Fail แปลง domain error เป็น HTTP status พร้อม log
// error ที่ไม่รู้จัก = 500 และ "ไม่เปิดเผยรายละเอียดออกไปข้างนอก"
func Fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		JSON(w, http.StatusNotFound, Envelope{Error: &ErrorBody{"NOT_FOUND", userMessage(err, "ไม่พบข้อมูลที่ต้องการ")}})
	case errors.Is(err, ErrUnauthorized):
		JSON(w, http.StatusUnauthorized, Envelope{Error: &ErrorBody{"UNAUTHORIZED", "กรุณาเข้าสู่ระบบ"}})
	case errors.Is(err, ErrForbidden):
		JSON(w, http.StatusForbidden, Envelope{Error: &ErrorBody{"FORBIDDEN", userMessage(err, "ไม่มีสิทธิ์เข้าถึง")}})
	case errors.Is(err, ErrBadRequest):
		// error พวกนี้ wrap ข้อความอธิบายมาด้วย (เช่น "รหัสผ่านสั้นเกินไป") จึงส่งต่อให้ผู้ใช้เห็น
		JSON(w, http.StatusBadRequest, Envelope{Error: &ErrorBody{"BAD_REQUEST", userMessage(err, "คำขอไม่ถูกต้อง")}})
	case errors.Is(err, ErrConflict):
		JSON(w, http.StatusConflict, Envelope{Error: &ErrorBody{"CONFLICT", userMessage(err, "ข้อมูลซ้ำกับที่มีอยู่")}})
	default:
		slog.Error("unhandled error", "err", err)
		JSON(w, http.StatusInternalServerError, Envelope{Error: &ErrorBody{"INTERNAL", "เกิดข้อผิดพลาดภายในระบบ"}})
	}
}

// userMessage ดึงข้อความหลัง ": " ที่ service wrap มา เพื่อบอกผู้ใช้ให้ตรงจุด
// ใช้เฉพาะกับ error ที่เราตั้งใจให้ผู้ใช้เห็น (BadRequest/Conflict) ไม่ใช่ error ภายใน
func userMessage(err error, fallback string) string {
	msg := err.Error()
	if _, detail, found := strings.Cut(msg, ": "); found && detail != "" {
		return detail
	}
	return fallback
}

// ─────────────────────── Middleware ───────────────────────

type Middleware func(http.Handler) http.Handler

// Chain ประกอบ middleware โดยให้ตัวแรกในลิสต์อยู่นอกสุด
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// statusRecorder ดัก status code ที่ handler เขียน เพื่อเอาไป log
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap ให้ http.ResponseController เข้าถึง writer จริงได้ (เช่น ปลด write deadline ตอนสตรีมวิดีโอ)
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

// Recover กัน panic ใน handler ไม่ให้ทำทั้ง process ตาย
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("panic ใน handler", "panic", rec, "path", r.URL.Path)
				JSON(w, http.StatusInternalServerError,
					Envelope{Error: &ErrorBody{"INTERNAL", "เกิดข้อผิดพลาดภายในระบบ"}})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// CORS อนุญาตเฉพาะ origin ที่อยู่ในลิสต์ — ห้ามใช้ "*" เพราะจะต้องส่ง cookie/Authorization
func CORS(allowed []string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && slices.Contains(allowed, origin) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Vary", "Origin")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
