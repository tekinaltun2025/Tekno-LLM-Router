package limits

import (
	"errors"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/store"
)

func TestProviderAndPersonLimits(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/l.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := New(st)
	p := config.Provider{ID: "p", Name: "P", RateLimitRPM: 1, RateLimitRPD: 10, RateLimitTPM: 1000}
	if err := m.CheckProvider(p, 10); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckProvider(p, 10); !errors.Is(err, ErrProviderLimit) {
		t.Fatalf("RPM not enforced: %v", err)
	}
	person := PersonLimits{ID: "u", DailyRequests: 1}
	if err := m.CheckPerson(person, 5); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckPerson(person, 5); !errors.Is(err, ErrPersonDailyRequests) {
		t.Fatalf("person request limit not enforced: %v", err)
	}
	u := m.PersonUsage("u")
	if u.RequestsDay != 2 {
		t.Fatalf("request usage %+v", u)
	}
}
