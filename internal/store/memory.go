// Package store holds contracted supplier prices.
package store

import (
	"context"
	"sync"
)

// Memory is an in-memory PriceStore, used by tests and for local runs without Postgres.
type Memory struct {
	mu     sync.RWMutex
	prices map[string]map[string]int64 // supplier -> sku -> cents
}

func NewMemory() *Memory { return &Memory{prices: map[string]map[string]int64{}} }

func (m *Memory) Set(supplier, sku string, cents int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.prices[supplier] == nil {
		m.prices[supplier] = map[string]int64{}
	}
	m.prices[supplier][sku] = cents
}

func (m *Memory) Prices(_ context.Context, supplier string, skus []string) (map[string]int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]int64, len(skus))
	for _, s := range skus {
		if c, ok := m.prices[supplier][s]; ok {
			out[s] = c
		}
	}
	return out, nil
}
