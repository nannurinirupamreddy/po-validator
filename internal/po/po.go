// Package po checks purchase orders against a supplier's contracted price list.
package po

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/nannurinirupamreddy/po-validator/internal/money"
)

// Line is one line of a purchase order as received over the API.
// UnitPrice is a decimal string ("12.50") so it is parsed exactly into cents.
type Line struct {
	SKU       string `json:"sku"`
	Quantity  int64  `json:"quantity"`
	UnitPrice string `json:"unit_price"`
}

type PurchaseOrder struct {
	ID       string `json:"id"`
	Supplier string `json:"supplier"`
	Lines    []Line `json:"lines"`
}

// Issue codes, stable so callers can branch on them.
const (
	CodePriceMismatch = "PRICE_MISMATCH"
	CodeUnknownSKU    = "UNKNOWN_SKU"
	CodeBadQuantity   = "BAD_QUANTITY"
	CodeBadPrice      = "BAD_PRICE"
	CodeDuplicateSKU  = "DUPLICATE_SKU"
)

type Issue struct {
	Line        int    `json:"line"` // 1-based, matching how people read an order
	SKU         string `json:"sku"`
	Code        string `json:"code"`
	Message     string `json:"message"`
	Billed      string `json:"billed,omitempty"`
	Contracted  string `json:"contracted,omitempty"`
	Overcharged string `json:"overcharged,omitempty"` // (billed - contracted) * qty when billed is higher
}

type Report struct {
	OrderID          string  `json:"order_id"`
	Supplier         string  `json:"supplier"`
	LinesChecked     int     `json:"lines_checked"`
	OK               bool    `json:"ok"`
	Issues           []Issue `json:"issues"`
	OrderTotal       string  `json:"order_total"`
	TotalOvercharged string  `json:"total_overcharged"`
}

// PriceStore returns contracted unit prices (in cents) for the given SKUs.
// SKUs with no contracted price are simply absent from the map.
type PriceStore interface {
	Prices(ctx context.Context, supplier string, skus []string) (map[string]int64, error)
}

// Validator compares billed prices with contracted ones. TolerancePct lets tiny
// differences (rounding on the supplier's side) pass; 0 means exact match.
type Validator struct {
	Store        PriceStore
	TolerancePct float64
}

// RequestError means the order itself is malformed (the caller's fault, HTTP 400).
type RequestError struct{ Msg string }

func (e *RequestError) Error() string { return e.Msg }

// ValidateRequest checks the shape of an order before any lookup happens.
func ValidateRequest(o PurchaseOrder) error {
	var missing []string
	if strings.TrimSpace(o.ID) == "" {
		missing = append(missing, "id")
	}
	if strings.TrimSpace(o.Supplier) == "" {
		missing = append(missing, "supplier")
	}
	if len(o.Lines) == 0 {
		missing = append(missing, "lines")
	}
	if len(missing) > 0 {
		return &RequestError{Msg: "missing required fields: " + strings.Join(missing, ", ")}
	}
	if len(o.Lines) > 1000 {
		return &RequestError{Msg: fmt.Sprintf("too many lines: %d (max 1000)", len(o.Lines))}
	}
	return nil
}

// Validate makes one store lookup for the whole order, then checks every line.
func (v Validator) Validate(ctx context.Context, o PurchaseOrder) (Report, error) {
	if err := ValidateRequest(o); err != nil {
		return Report{}, err
	}
	skus := make([]string, 0, len(o.Lines))
	seen := map[string]bool{}
	for _, l := range o.Lines {
		if !seen[l.SKU] {
			seen[l.SKU] = true
			skus = append(skus, l.SKU)
		}
	}
	sort.Strings(skus)
	prices, err := v.Store.Prices(ctx, o.Supplier, skus)
	if err != nil {
		return Report{}, fmt.Errorf("price lookup: %w", err)
	}

	rep := Report{OrderID: o.ID, Supplier: o.Supplier, LinesChecked: len(o.Lines), Issues: []Issue{}}
	var total, over int64
	firstLine := map[string]int{}
	for i, l := range o.Lines {
		n := i + 1
		if prev, dup := firstLine[l.SKU]; dup {
			rep.Issues = append(rep.Issues, Issue{Line: n, SKU: l.SKU, Code: CodeDuplicateSKU,
				Message: fmt.Sprintf("SKU already billed on line %d", prev)})
		} else {
			firstLine[l.SKU] = n
		}
		if l.Quantity <= 0 || l.Quantity > 1_000_000 {
			rep.Issues = append(rep.Issues, Issue{Line: n, SKU: l.SKU, Code: CodeBadQuantity,
				Message: fmt.Sprintf("quantity %d must be between 1 and 1,000,000", l.Quantity)})
			continue
		}
		billed, err := money.ParseCents(l.UnitPrice)
		if err != nil {
			rep.Issues = append(rep.Issues, Issue{Line: n, SKU: l.SKU, Code: CodeBadPrice, Message: err.Error()})
			continue
		}
		total += billed * l.Quantity
		contracted, ok := prices[l.SKU]
		if !ok {
			rep.Issues = append(rep.Issues, Issue{Line: n, SKU: l.SKU, Code: CodeUnknownSKU,
				Message: "no contracted price for this SKU and supplier"})
			continue
		}
		if !withinTolerance(billed, contracted, v.TolerancePct) {
			is := Issue{Line: n, SKU: l.SKU, Code: CodePriceMismatch,
				Billed: money.Format(billed), Contracted: money.Format(contracted),
				Message: fmt.Sprintf("billed %s, contracted %s", money.Format(billed), money.Format(contracted))}
			if billed > contracted {
				d := (billed - contracted) * l.Quantity
				is.Overcharged = money.Format(d)
				over += d
			}
			rep.Issues = append(rep.Issues, is)
		}
	}
	rep.OK = len(rep.Issues) == 0
	rep.OrderTotal = money.Format(total)
	rep.TotalOvercharged = money.Format(over)
	return rep, nil
}

// withinTolerance compares in integer math: |billed-contracted|*10000 <= contracted*pct*100.
func withinTolerance(billed, contracted int64, pct float64) bool {
	diff := billed - contracted
	if diff < 0 {
		diff = -diff
	}
	allowed := int64(float64(contracted) * pct * 100) // basis points of a cent * 100
	return diff*10000 <= allowed
}
