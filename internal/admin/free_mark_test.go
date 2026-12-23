package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// "$0" işareti konur ve kaldırılır; model listesinin geri yazılması, gizle/geri getir ve
// "Modelleri getir" işareti silmez.
func TestSetModelFreeSurvivesRewrites(t *testing.T) {
	app, srv := testApp(t)
	up := jsonServer(t, func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, map[string]any{"data": []any{map[string]any{"id": "alpha"}}})
	})
	pointCustomTestAt(t, app, up.URL+"/v1")
	discover := func() {
		t.Helper()
		p, _ := app.Config().Provider("custom-test")
		if _, err := srv.discoverModels(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	discover()
	id := ""
	for _, m := range app.Config().Models {
		if m.ProviderID == "custom-test" {
			id = m.ID
		}
	}
	isFree := func() bool {
		for _, m := range app.Config().Models {
			if m.ID == id {
				return m.Free
			}
		}
		t.Fatalf("model kayboldu: %q", id)
		return false
	}
	call := func(h func(http.ResponseWriter, *http.Request, sessionCtx), body string) int {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest("POST", "/admin/api/x", strings.NewReader(body)), sessionCtx{})
		return rec.Code
	}
	if c := call(srv.setModelFree, `{"id":"`+id+`","free":true}`); c != 200 || !isFree() {
		t.Fatalf("işaret konmalı: %d %v", c, isFree())
	}
	rec := httptest.NewRecorder()
	srv.getModels(rec, httptest.NewRequest("GET", "/admin/api/models", nil), sessionCtx{})
	body := strings.ReplaceAll(strings.ReplaceAll(rec.Body.String(), `,"stale":true`, ""), `,"stale":false`, "")
	if c := call(srv.putModels, body); c != 200 || !isFree() {
		t.Fatalf("model listesi geri yazılınca işaret kalmalı: %d %v", c, isFree())
	}
	// İşaretten önce açılmış bir sayfanın tabloyu kaydetmesi işareti silmemeli.
	stale := strings.ReplaceAll(body, `,"free":true`, "")
	if stale == body {
		t.Fatal("model listesinde free alanı bekleniyordu")
	}
	if c := call(srv.putModels, stale); c != 200 || !isFree() {
		t.Fatalf("bayat tablo işareti silmemeli: %d %v", c, isFree())
	}
	if c := call(srv.hideCatalogModel, `{"id":"`+id+`"}`); c != 200 {
		t.Fatalf("gizle: %d", c)
	}
	if c := call(srv.unhideCatalogModel, `{"id":"`+id+`"}`); c != 200 || !isFree() {
		t.Fatalf("geri getirince işaret kalmalı: %d %v", c, isFree())
	}
	discover()
	if !isFree() {
		t.Fatal("keşif işareti silmemeli")
	}
	if c := call(srv.setModelFree, `{"id":"`+id+`","free":false}`); c != 200 || isFree() {
		t.Fatalf("işaret kalkmalı: %d %v", c, isFree())
	}
	if c := call(srv.setModelFree, `{"id":"yok/model","free":true}`); c != 404 {
		t.Fatalf("bilinmeyen model 404 olmalı: %d", c)
	}
}
