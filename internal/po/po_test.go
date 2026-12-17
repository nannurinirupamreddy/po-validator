package po

import (
	"context"
	"errors"
	"testing"

	"github.com/nannurinirupamreddy/po-validator/internal/store"
)

func newStore() *store.Memory {
	m := store.NewMemory()
	m.Set("acme", "BOLT", 45)
	m.Set("acme", "NUT", 12)
	m.Set("acme", "GLOVE", 899)
	m.Set("other", "BOLT", 99) // same SKU, different supplier: must not leak across
	return m
}

func codes(r Report) []string {
	out := []string{}
	for _, i := range r.Issues {
		out = append(out, i.Code)
	}
	return out
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name      string
		tol       float64
		lines     []Line
		wantCodes []string
		wantOver  string
		wantTotal string
	}{
		{"all match", 0, []Line{{"BOLT", 100, "0.45"}, {"NUT", 100, "0.12"}}, []string{}, "0.00", "57.00"},
		{"overcharge counts qty", 0, []Line{{"GLOVE", 10, "9.49"}}, []string{CodePriceMismatch}, "5.00", "94.90"},
		{"undercharge flagged, not overcharge", 0, []Line{{"GLOVE", 1, "8.00"}}, []string{CodePriceMismatch}, "0.00", "8.00"},
		{"unknown sku", 0, []Line{{"WIDGET", 1, "1.00"}}, []string{CodeUnknownSKU}, "0.00", "1.00"},
		{"zero qty", 0, []Line{{"BOLT", 0, "0.45"}}, []string{CodeBadQuantity}, "0.00", "0.00"},
		{"negative qty", 0, []Line{{"BOLT", -5, "0.45"}}, []string{CodeBadQuantity}, "0.00", "0.00"},
		{"bad price", 0, []Line{{"BOLT", 1, "0.455"}}, []string{CodeBadPrice}, "0.00", "0.00"},
		{"duplicate sku", 0, []Line{{"BOLT", 1, "0.45"}, {"BOLT", 2, "0.45"}}, []string{CodeDuplicateSKU}, "0.00", "1.35"},
		{"within 2% tolerance", 2, []Line{{"GLOVE", 1, "9.15"}}, []string{}, "0.00", "9.15"},
		{"just over 2% tolerance", 2, []Line{{"GLOVE", 1, "9.18"}}, []string{CodePriceMismatch}, "0.19", "9.18"},
		{"one cent past 2% boundary", 2, []Line{{"GLOVE", 1, "9.17"}}, []string{CodePriceMismatch}, "0.18", "9.17"},
		{"mixed problems", 0, []Line{{"BOLT", 10, "0.50"}, {"WIDGET", 1, "2.00"}, {"NUT", 0, "0.12"}},
			[]string{CodePriceMismatch, CodeUnknownSKU, CodeBadQuantity}, "0.50", "7.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := Validator{Store: newStore(), TolerancePct: tt.tol}
			rep, err := v.Validate(context.Background(), PurchaseOrder{ID: "PO-1", Supplier: "acme", Lines: tt.lines})
			if err != nil {
				t.Fatal(err)
			}
			got := codes(rep)
			if len(got) != len(tt.wantCodes) {
				t.Fatalf("codes = %v, want %v", got, tt.wantCodes)
			}
			for i := range got {
				if got[i] != tt.wantCodes[i] {
					t.Fatalf("codes = %v, want %v", got, tt.wantCodes)
				}
			}
			if rep.OK != (len(tt.wantCodes) == 0) {
				t.Errorf("OK = %v with codes %v", rep.OK, got)
			}
			if rep.TotalOvercharged != tt.wantOver {
				t.Errorf("TotalOvercharged = %s, want %s", rep.TotalOvercharged, tt.wantOver)
			}
			if rep.OrderTotal != tt.wantTotal {
				t.Errorf("OrderTotal = %s, want %s", rep.OrderTotal, tt.wantTotal)
			}
		})
	}
}

func TestPricesDoNotLeakAcrossSuppliers(t *testing.T) {
	v := Validator{Store: newStore()}
	rep, _ := v.Validate(context.Background(), PurchaseOrder{ID: "PO-2", Supplier: "other", Lines: []Line{{"NUT", 1, "0.12"}}})
	if len(rep.Issues) != 1 || rep.Issues[0].Code != CodeUnknownSKU {
		t.Fatalf("NUT is only contracted with acme; got %+v", rep.Issues)
	}
}

func TestRequestErrors(t *testing.T) {
	v := Validator{Store: newStore()}
	cases := map[string]PurchaseOrder{
		"no id":       {Supplier: "acme", Lines: []Line{{"BOLT", 1, "0.45"}}},
		"no supplier": {ID: "x", Lines: []Line{{"BOLT", 1, "0.45"}}},
		"no lines":    {ID: "x", Supplier: "acme"},
		"too many":    {ID: "x", Supplier: "acme", Lines: make([]Line, 1001)},
	}
	for name, o := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := v.Validate(context.Background(), o)
			var re *RequestError
			if !errors.As(err, &re) {
				t.Fatalf("want *RequestError, got %v", err)
			}
		})
	}
}

type failingStore struct{}

func (failingStore) Prices(context.Context, string, []string) (map[string]int64, error) {
	return nil, errors.New("connection refused")
}

func TestStoreErrorIsNotARequestError(t *testing.T) {
	_, err := Validator{Store: failingStore{}}.Validate(context.Background(),
		PurchaseOrder{ID: "x", Supplier: "acme", Lines: []Line{{"BOLT", 1, "0.45"}}})
	var re *RequestError
	if err == nil || errors.As(err, &re) {
		t.Fatalf("want a plain store error, got %v", err)
	}
}

type countingStore struct {
	*store.Memory
	calls    int
	lastSKUs []string
}

func (c *countingStore) Prices(ctx context.Context, s string, skus []string) (map[string]int64, error) {
	c.calls++
	c.lastSKUs = skus
	return c.Memory.Prices(ctx, s, skus)
}

func TestOneLookupPerOrder(t *testing.T) {
	cs := &countingStore{Memory: newStore()}
	lines := []Line{{"BOLT", 1, "0.45"}, {"NUT", 1, "0.12"}, {"GLOVE", 1, "8.99"}, {"BOLT", 1, "0.45"}}
	_, _ = Validator{Store: cs}.Validate(context.Background(), PurchaseOrder{ID: "x", Supplier: "acme", Lines: lines})
	if cs.calls != 1 {
		t.Fatalf("store called %d times, want 1", cs.calls)
	}
	if len(cs.lastSKUs) != 3 {
		t.Fatalf("store asked for %v, want each SKU once", cs.lastSKUs)
	}
}

func BenchmarkValidate100Lines(b *testing.B) {
	m := store.NewMemory()
	lines := make([]Line, 100)
	for i := range lines {
		sku := "SKU-" + string(rune('A'+i%26)) + string(rune('A'+i/26))
		m.Set("acme", sku, 1000)
		lines[i] = Line{SKU: sku, Quantity: 5, UnitPrice: "10.00"}
	}
	lines[7].UnitPrice = "10.50"
	v := Validator{Store: m}
	o := PurchaseOrder{ID: "bench", Supplier: "acme", Lines: lines}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = v.Validate(context.Background(), o)
	}
}
