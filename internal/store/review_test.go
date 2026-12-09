package store

import (
	"testing"
	"time"
)

func TestMonthSeriesStartOnMonthEnd(t *testing.T) {
	for _, now := range []time.Time{
		time.Date(2026, 3, 31, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 5, 31, 23, 0, 0, 0, time.UTC),
		time.Date(2024, 3, 30, 1, 0, 0, 0, time.UTC),
	} {
		got := monthSeriesStart(now, 2)
		want := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, time.UTC)
		if !got.Equal(want) {
			t.Fatalf("now=%s: first=%s want %s", now.Format("2006-01-02"), got.Format("2006-01-02"), want.Format("2006-01-02"))
		}
	}
}

// DailySpend ve DailySeries aynı pencereyi (bugün dahil N gün) kapsamalı.
func TestDailySpendWindowMatchesDailySeries(t *testing.T) {
	st := openTestStore(t)
	now := time.Now().UTC()
	insertReq(t, st, "in", now.AddDate(0, 0, -2), 10, "ok")
	insertReq(t, st, "out", now.AddDate(0, 0, -3), 10, "ok") // 3 günlük pencerenin dışında
	spend, err := st.DailySpend(3)
	if err != nil {
		t.Fatal(err)
	}
	series, _ := st.DailySeries(3)
	var n, m int64
	for _, p := range spend {
		n += p.Count
	}
	for _, p := range series {
		m += p.Count
	}
	if n != 1 || m != 1 {
		t.Fatalf("spend count=%d series count=%d, want both 1", n, m)
	}
}

func TestListRequestsLimitCapIs1000(t *testing.T) {
	st := openTestStore(t)
	now := time.Now().UTC()
	for i := 0; i < 1100; i++ {
		insertReq(t, st, "r"+time.Duration(i).String(), now.Add(-time.Duration(i)*time.Second), 2, "ok")
	}
	rows, err := st.ListRequests(RequestFilter{Limit: 5000})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1000 {
		t.Fatalf("limit 5000 returned %d rows, want 1000", len(rows))
	}
	rows, _ = st.ListRequests(RequestFilter{})
	if len(rows) != 100 {
		t.Fatalf("default limit returned %d rows, want 100", len(rows))
	}
}

// Anahtar sıfırlama iptal edilmiş kişiyi geri AÇMAZ; yoksa hata döner.
func TestResetPersonKeyKeepsRevocation(t *testing.T) {
	st := openTestStore(t)
	if err := st.CreatePerson(Person{ID: "p1", Name: "A"}, "h1"); err != nil {
		t.Fatal(err)
	}
	if err := st.DisablePerson("p1", true); err != nil {
		t.Fatal(err)
	}
	if err := st.ResetPersonKey("p1", "h2", "pre"); err != nil {
		t.Fatal(err)
	}
	p, ok, _ := st.PersonByID("p1")
	if !ok || !p.Disabled || p.KeyHash != "h2" || p.KeyPrefix != "pre" {
		t.Fatalf("person after reset: %+v", p)
	}
	if err := st.ResetPersonKey("nobody", "h", "p"); err == nil {
		t.Fatal("reset of unknown person returned no error")
	}
}

// Çift onay ikinci kez anahtarı değiştirmemeli.
func TestApprovePairingWithKeyIsSingleShot(t *testing.T) {
	st := openTestStore(t)
	if err := st.CreatePerson(Person{ID: "p1", Name: "A"}, "orig"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreatePairing("pr1", "s", "c", "dev", "", "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.ApprovePairingWithKey("pr1", "p1", "ct1", "h1", "k1", "pub"); err != nil {
		t.Fatal(err)
	}
	if err := st.ApprovePairingWithKey("pr1", "p1", "ct2", "h2", "k2", ""); err != ErrPairingNotPending {
		t.Fatalf("second approval error = %v, want ErrPairingNotPending", err)
	}
	p, _, _ := st.PersonByID("p1")
	if p.KeyHash != "h1" || p.PublicKey != "pub" {
		t.Fatalf("second approval altered the person: %+v", p)
	}
	if err := st.ApprovePairing("pr1", "p1", "x"); err != ErrPairingNotPending {
		t.Fatalf("ApprovePairing on approved pairing = %v", err)
	}
}

func TestUpdatePeopleLimitsIsAtomicAndTargeted(t *testing.T) {
	st := openTestStore(t)
	_ = st.CreatePerson(Person{ID: "a", Name: "A", DailyRequests: 5}, "ha")
	_ = st.CreatePerson(Person{ID: "b", Name: "B"}, "hb")
	_ = st.DisablePerson("a", true)
	err := st.UpdatePeopleLimits([]PersonLimits{{ID: "a", DailyRequests: 9}, {ID: "zz", DailyRequests: 1}})
	if err == nil {
		t.Fatal("unknown person accepted")
	}
	if p, _, _ := st.PersonByID("a"); p.DailyRequests != 5 {
		t.Fatalf("partial write leaked: %d", p.DailyRequests)
	}
	if err := st.UpdatePeopleLimits([]PersonLimits{{ID: "a", DailyRequests: 9}}); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := st.PersonByID("a"); p.DailyRequests != 9 || !p.Disabled {
		t.Fatalf("limits write touched other fields: %+v", p)
	}
}
