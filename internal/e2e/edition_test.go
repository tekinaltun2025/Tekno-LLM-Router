package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/tekinaltun/llm-router/internal/edition"
)

// get, çerezsiz GET yapar; durum, Content-Type ve gövdeyi verir.
func edGet(t *testing.T, url string) (int, string, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Content-Type"), string(b)
}

// /admin/api/me sunucunun paketini bildirir (her sürümde).
func TestMeReportsEdition(t *testing.T) {
	h := newHarness(t, opts{})
	ad, cookies, _ := adminLogin(t, h, "pw-edition-123")
	resp, b := adminDo(t, "GET", ad.URL+"/admin/api/me", nil, cookies, "")
	if resp.StatusCode != 200 {
		t.Fatalf("me %d %s", resp.StatusCode, b)
	}
	var me struct {
		Edition string `json:"edition"`
	}
	if err := json.Unmarshal(b, &me); err != nil {
		t.Fatal(err)
	}
	if me.Edition == "" || me.Edition != edition.Name {
		t.Fatalf("me.edition = %q, istenen %q", me.Edition, edition.Name)
	}
}
