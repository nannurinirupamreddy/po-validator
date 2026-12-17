package money

import (
	"errors"
	"testing"
)

func TestParseCents(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{"12.50", 1250, false},
		{"12.5", 1250, false},
		{"12", 1200, false},
		{"0.07", 7, false},
		{" 3.10 ", 310, false},
		{"0", 0, false},
		{"", 0, true},
		{"-1.00", 0, true},
		{"1.234", 0, true},
		{"1e3", 0, true},
		{"1.", 0, true},
		{".5", 0, true},
		{"1,000.00", 0, true},
		{"abc", 0, true},
		{"100000000000", 0, true}, // over the $10B cap
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseCents(tt.in)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("ParseCents(%q) err = %v, want ErrInvalid", tt.in, err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("ParseCents(%q) = %d, %v; want %d", tt.in, got, err, tt.want)
			}
		})
	}
}

func TestFormat(t *testing.T) {
	for in, want := range map[int64]string{0: "0.00", 7: "0.07", 1250: "12.50", -305: "-3.05"} {
		if got := Format(in); got != want {
			t.Errorf("Format(%d) = %q, want %q", in, got, want)
		}
	}
}
