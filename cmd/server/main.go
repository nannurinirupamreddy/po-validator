// Command server runs the purchase-order validation API.
//
//	DATABASE_URL=postgres://... ./server   # prices from Postgres
//	./server                                # in-memory demo prices
package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	_ "github.com/lib/pq"

	"github.com/nannurinirupamreddy/po-validator/internal/api"
	"github.com/nannurinirupamreddy/po-validator/internal/po"
	"github.com/nannurinirupamreddy/po-validator/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	tol, _ := strconv.ParseFloat(getenv("PRICE_TOLERANCE_PCT", "0"), 64)

	srv := &api.Server{Log: log}
	if url := os.Getenv("DATABASE_URL"); url != "" {
		db, err := sql.Open("postgres", url)
		if err != nil {
			log.Error("open db", "err", err)
			os.Exit(1)
		}
		db.SetMaxOpenConns(10)
		pg := store.Postgres{DB: db}
		srv.Validator = po.Validator{Store: pg, TolerancePct: tol}
		srv.DB = pg
	} else {
		mem := store.NewMemory()
		mem.Set("acme-industrial", "BOLT-M8", 45)
		mem.Set("acme-industrial", "NUT-M8", 12)
		mem.Set("acme-industrial", "GLOVE-NITRL", 899)
		srv.Validator = po.Validator{Store: mem, TolerancePct: tol}
		log.Warn("DATABASE_URL not set; using in-memory demo prices")
	}

	hs := &http.Server{
		Addr:              ":" + getenv("PORT", "8080"),
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	go func() {
		log.Info("listening", "addr", hs.Addr)
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("serve", "err", err)
			os.Exit(1)
		}
	}()

	// Graceful shutdown: finish in-flight requests on SIGINT/SIGTERM.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = hs.Shutdown(ctx)
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
