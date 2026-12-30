package store

import (
	"testing"
	"time"
)

// Sağlık listesi "son 10"u seçebilmek için her kaydın güncellenme anını taşımalı.
func TestListHealthReturnsUpdatedAt(t *testing.T) {
	st := openTestStore(t)
	before := time.Now().Add(-time.Second)
	st.SetHealth("p/b", 1, time.Time{}, "x")
	st.SetHealth("p/a", 0, time.Time{}, "")
	rows, err := st.ListHealth()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ModelID != "p/a" { // sıra değişmedi: model kimliğine göre
		t.Fatalf("rows: %+v", rows)
	}
	for _, r := range rows {
		if r.UpdatedAt.Before(before) || r.UpdatedAt.After(time.Now().Add(time.Second)) {
			t.Fatalf("updated_at: %+v", r)
		}
	}
}
