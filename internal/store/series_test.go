package store

import (
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.TempDir() + "/router.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func insertReq(t *testing.T, st *Store, id string, ts time.Time, tokens int64, status string) {
	t.Helper()
	_, err := st.db.Exec(`INSERT INTO requests
 (id,ts,provider,model,status,input_tokens,output_tokens,cost_usd)
 VALUES (?,?,?,?,?,?,?,?)`, id, ts.UnixMilli(), "p", "m", status, tokens/2, tokens/2, 0.01)
	if err != nil {
		t.Fatal(err)
	}
}

// Günlük seri boş günleri sıfırla doldurmalı: grafik kesintisiz çizilsin.
func TestDailySeriesFillsGaps(t *testing.T) {
	st := openTestStore(t)
	now := time.Now().UTC()
	insertReq(t, st, "a", now.AddDate(0, 0, -2), 100, "ok")
	insertReq(t, st, "b", now.AddDate(0, 0, -2), 50, "error")
	insertReq(t, st, "c", now, 300, "ok")

	points, err := st.DailySeries(7)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 7 {
		t.Fatalf("got %d points, want 7", len(points))
	}
	// Günler artan sırada olmalı.
	for i := 1; i < len(points); i++ {
		if points[i-1].Day >= points[i].Day {
			t.Fatalf("days are not ordered: %v", points)
		}
	}
	var total int64
	for _, p := range points {
		total += p.Requests
	}
	if total != 3 {
		t.Fatalf("total requests = %d, want 3", total)
	}
	found := false
	for _, p := range points {
		if p.Requests == 2 {
			found = true
			if p.Tokens != 150 {
				t.Fatalf("tokens = %d, want 150", p.Tokens)
			}
			if p.Errors != 1 {
				t.Fatalf("errors = %d, want 1", p.Errors)
			}
		}
	}
	if !found {
		t.Fatal("the day with two requests was not aggregated")
	}
}

// Aylık seri de son N ayı sıfırlarla doldurup artan sırada döner.
func TestMonthlySeriesOrderAndFill(t *testing.T) {
	st := openTestStore(t)
	now := time.Now().UTC()
	insertReq(t, st, "m1", now, 10, "ok")

	points, err := st.MonthlySeries(6)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 6 {
		t.Fatalf("got %d points, want 6", len(points))
	}
	last := points[len(points)-1]
	if last.Requests != 1 {
		t.Fatalf("current month requests = %d, want 1", last.Requests)
	}
	for i := 1; i < len(points); i++ {
		if points[i-1].Day >= points[i].Day {
			t.Fatalf("months are not ordered: %v", points)
		}
	}
}
