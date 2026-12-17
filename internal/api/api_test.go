package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nannurinirupamreddy/po-validator/internal/po"
	"github.com/nannurinirupamreddy/po-validator/internal/store"
)

func testServer(s po.PriceStore, db Pinger) http.Handler {
	if s == nil {
		m := store.NewMemory()
		m.Set("acme", "BOLT", 45)
		m.Set("acme", "GLOVE", 899)
		s = m
	}
	return (&Server{Validator: po.Validator{Store: s}, DB: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}).Routes()
}

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestValidateEndpoint(t *testing.T) {
	h := testServer(nil, nil)
	tests := []struct {
		name     string
		body     string
		wantCode int
		wantOK   *bool
	}{
		{"clean order", `{"id":"PO-1","supplier":"acme","lines":[{"sku":"BOLT","quantity":10,"unit_price":"0.45"}]}`, 200, ptr(true)},
		{"overcharged order", `{"id":"PO-2","supplier":"acme","lines":[{"sku":"GLOVE","quantity":2,"unit_price":"9.99"}]}`, 200, ptr(false)},
		{"missing supplier", `{"id":"PO-3","lines":[{"sku":"BOLT","quantity":1,"unit_price":"0.45"}]}`, 400, nil},
		{"unknown field", `{"id":"PO-4","supplier":"acme","lines":[{"sku":"BOLT","quantity":1,"unit_price":"0.45"}],"discount":5}`, 400, nil},
		{"broken json", `{"id":`, 400, nil},
		{"price as number is rejected", `{"id":"PO-5","supplier":"acme","lines":[{"sku":"BOLT","quantity":1,"unit_price":0.45}]}`, 400, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, h, "POST", "/v1/orders/validate", tt.body)
			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantCode, rec.Body)
			}
			if tt.wantOK != nil {
				var rep po.Report
				if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
					t.Fatal(err)
				}
				if rep.OK != *tt.wantOK {
					t.Fatalf("ok = %v, want %v: %+v", rep.OK, *tt.wantOK, rep)
				}
			}
		})
	}
}

func TestOverchargeAmountInResponse(t *testing.T) {
	rec := do(t, testServer(nil, nil), "POST", "/v1/orders/validate",
		`{"id":"PO-9","supplier":"acme","lines":[{"sku":"GLOVE","quantity":3,"unit_price":"9.99"}]}`)
	var rep po.Report
	_ = json.Unmarshal(rec.Body.Bytes(), &rep)
	if rep.TotalOvercharged != "3.00" || rep.Issues[0].Contracted != "8.99" {
		t.Fatalf("got %+v", rep)
	}
}

func TestBodyLimit(t *testing.T) {
	big := `{"id":"x","supplier":"acme","lines":[{"sku":"` + strings.Repeat("A", maxBody) + `","quantity":1,"unit_price":"1"}]}`
	if rec := do(t, testServer(nil, nil), "POST", "/v1/orders/validate", big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
}

func TestBatch(t *testing.T) {
	h := testServer(nil, nil)
	body := `{"orders":[
	 {"id":"A","supplier":"acme","lines":[{"sku":"BOLT","quantity":1,"unit_price":"0.45"}]},
	 {"id":"B","supplier":"acme","lines":[{"sku":"BOLT","quantity":1,"unit_price":"0.50"}]},
	 {"id":"C","supplier":"acme","lines":[{"sku":"NOPE","quantity":1,"unit_price":"1.00"}]}]}`
	rec := do(t, h, "POST", "/v1/orders/validate-batch", body)
	var out batchResp
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || out.Checked != 3 || out.Flagged != 2 {
		t.Fatalf("status %d, got %+v", rec.Code, out)
	}
	if rec := do(t, h, "POST", "/v1/orders/validate-batch", `{"orders":[]}`); rec.Code != 400 {
		t.Fatalf("empty batch status = %d, want 400", rec.Code)
	}
}

type brokenStore struct{}

func (brokenStore) Prices(context.Context, string, []string) (map[string]int64, error) {
	return nil, errors.New("pq: password authentication failed for user admin")
}

func TestStoreFailureIs500WithoutLeakingDetails(t *testing.T) {
	rec := do(t, testServer(brokenStore{}, nil), "POST", "/v1/orders/validate",
		`{"id":"PO-1","supplier":"acme","lines":[{"sku":"BOLT","quantity":1,"unit_price":"0.45"}]}`)
	if rec.Code != 500 || bytes.Contains(rec.Body.Bytes(), []byte("password")) {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
}

type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

func TestHealthAndReadiness(t *testing.T) {
	if rec := do(t, testServer(nil, nil), "GET", "/healthz", ""); rec.Code != 200 {
		t.Fatalf("healthz = %d", rec.Code)
	}
	if rec := do(t, testServer(nil, pinger{}), "GET", "/readyz", ""); rec.Code != 200 {
		t.Fatalf("readyz with healthy db = %d", rec.Code)
	}
	if rec := do(t, testServer(nil, pinger{errors.New("down")}), "GET", "/readyz", ""); rec.Code != 503 {
		t.Fatalf("readyz with db down = %d, want 503", rec.Code)
	}
}

func TestWrongMethod(t *testing.T) {
	if rec := do(t, testServer(nil, nil), "GET", "/v1/orders/validate", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func ptr(b bool) *bool { return &b }
