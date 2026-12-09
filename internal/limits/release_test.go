package limits

import (
	"testing"

	"github.com/tekinaltun/llm-router/internal/store"
)

func TestReleasePersonRefundsRequestCounters(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/l.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := New(st)
	p := PersonLimits{ID: "u", DailyRequests: 1}
	if err := m.CheckPerson(p, 50); err != nil {
		t.Fatal(err)
	}
	m.ReleasePerson("u", 50)
	u := m.PersonUsage("u")
	if u.RequestsDay != 0 || u.RequestsMonth != 0 || u.TokensDay != 0 || u.TokensMonth != 0 {
		t.Fatalf("iade eksik: %+v", u)
	}
	if err := m.CheckPerson(p, 50); err != nil {
		t.Fatalf("iadeden sonra istek reddedildi: %v", err)
	}
}
