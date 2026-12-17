// Package api exposes the validator over HTTP.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/nannurinirupamreddy/po-validator/internal/po"
)

const maxBody = 1 << 20 // 1 MiB per request

type Pinger interface {
	Ping(ctx context.Context) error
}

type Server struct {
	Validator po.Validator
	DB        Pinger // nil when running on the in-memory store
	Log       *slog.Logger
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/orders/validate", s.validateOne)
	mux.HandleFunc("POST /v1/orders/validate-batch", s.validateBatch)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", s.ready)
	return s.logRequests(mux)
}

func (s *Server) validateOne(w http.ResponseWriter, r *http.Request) {
	var o po.PurchaseOrder
	if !decode(w, r, &o) {
		return
	}
	rep, err := s.Validator.Validate(r.Context(), o)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

type batchReq struct {
	Orders []po.PurchaseOrder `json:"orders"`
}
type batchResp struct {
	Checked int         `json:"checked"`
	Flagged int         `json:"flagged"`
	Reports []po.Report `json:"reports"`
}

func (s *Server) validateBatch(w http.ResponseWriter, r *http.Request) {
	var req batchReq
	if !decode(w, r, &req) {
		return
	}
	if len(req.Orders) == 0 || len(req.Orders) > 100 {
		writeErr(w, http.StatusBadRequest, "orders must contain 1 to 100 purchase orders")
		return
	}
	out := batchResp{Reports: make([]po.Report, 0, len(req.Orders))}
	for _, o := range req.Orders {
		rep, err := s.Validator.Validate(r.Context(), o)
		if err != nil {
			s.fail(w, err)
			return
		}
		out.Checked++
		if !rep.OK {
			out.Flagged++
		}
		out.Reports = append(out.Reports, rep)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if s.DB != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.DB.Ping(ctx); err != nil {
			writeErr(w, http.StatusServiceUnavailable, "database unavailable")
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

// fail maps malformed orders to 400 and anything else (store failures) to 500,
// without leaking internal error text to the caller.
func (s *Server) fail(w http.ResponseWriter, err error) {
	var reqErr *po.RequestError
	if errors.As(err, &reqErr) {
		writeErr(w, http.StatusBadRequest, reqErr.Msg)
		return
	}
	s.Log.Error("validate failed", "err", err)
	writeErr(w, http.StatusInternalServerError, "internal error")
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body over 1 MiB")
			return false
		}
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(c int) { r.code = c; r.ResponseWriter.WriteHeader(c) }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.Log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.code,
			"ms", float64(time.Since(start).Microseconds())/1000)
	})
}
