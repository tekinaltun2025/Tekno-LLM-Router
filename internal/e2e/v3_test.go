package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/secure"
)

// v3Call, yönetim API'sine istek atıp gövdeyi harita olarak döndürür.
func (f *modelCheckFixture) v3Call(t *testing.T, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var b []byte
	if body != nil {
		b = mustJSON(body)
	}
	resp, out := adminDo(t, method, f.url+path, b, f.cookies, f.csrf)
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	return resp.StatusCode, m
}

// apiStatus, kişi anahtarıyla API'ye bir istek atıp durum kodunu döndürür.
func (h *harness) apiStatus(t *testing.T, key string) int {
	t.Helper()
	resp, _ := h.post(t, "/v1/chat/completions", openAIBody("auto", false), map[string]string{"Authorization": "Bearer " + key})
	return resp.StatusCode
}

func TestUIModeSettingAndMe(t *testing.T) {
	f := newModelCheckFixture(t)
	_, me := f.v3Call(t, "GET", "/admin/api/me", nil)
	if me["ui_mode"] != "basic" {
		t.Fatalf("default /me ui_mode = %v", me["ui_mode"])
	}
	if code, m := f.v3Call(t, "PUT", "/admin/api/settings", map[string]any{"ui_mode": "turbo"}); code != 400 {
		t.Fatalf("invalid ui_mode: %d %v", code, m)
	}
	if got := f.h.app.Config().UIMode; got != "basic" {
		t.Fatalf("invalid value changed config: %q", got)
	}
	if code, m := f.v3Call(t, "PUT", "/admin/api/settings", map[string]any{"ui_mode": "advanced"}); code != 200 {
		t.Fatalf("valid ui_mode: %d %v", code, m)
	}
	_, me = f.v3Call(t, "GET", "/admin/api/me", nil)
	if me["ui_mode"] != "advanced" {
		t.Fatalf("/me after PUT: %v", me["ui_mode"])
	}
	// Kısmi gövde: alan yoksa değişmez.
	if code, _ := f.v3Call(t, "PUT", "/admin/api/settings", map[string]any{"language": "en"}); code != 200 {
		t.Fatal("settings put failed")
	}
	if got := f.h.app.Config().UIMode; got != "advanced" {
		t.Fatalf("absent ui_mode reset the mode: %q", got)
	}
}

func TestPersonPauseResumeDelete(t *testing.T) {
	f := newModelCheckFixture(t)
	code, c := f.v3Call(t, "POST", "/admin/api/people", map[string]any{"name": "ayse", "kind": "person", "rate_limit_per_min": 100, "max_concurrency": 2})
	if code != 200 {
		t.Fatalf("create: %d %v", code, c)
	}
	id := c["person"].(map[string]any)["id"].(string)
	key := c["api_key"].(string)
	base := "/admin/api/people/" + id

	if got := f.h.apiStatus(t, key); got != 200 {
		t.Fatalf("fresh key rejected: %d", got)
	}
	findRow := func() map[string]any {
		_, l := f.v3Call(t, "GET", "/admin/api/people", nil)
		for _, r := range l["people"].([]any) {
			if m := r.(map[string]any); m["id"] == id {
				return m
			}
		}
		return nil
	}
	row := findRow()
	if row == nil || row["key_stored"] != true || row["disabled"] != false || row["deleted"] != false {
		t.Fatalf("new person row: %v", row)
	}

	// Duraklat.
	code, m := f.v3Call(t, "POST", base+"/enabled", map[string]any{"enabled": false})
	if code != 200 || m["ok"] != true || m["enabled"] != false {
		t.Fatalf("pause: %d %v", code, m)
	}
	if got := f.h.apiStatus(t, key); got != 401 {
		t.Fatalf("paused key accepted: %d", got)
	}
	if row := findRow(); row == nil || row["disabled"] != true || row["deleted"] != false || row["key_stored"] != true {
		t.Fatalf("paused row: %v", row)
	}
	// Duraklatılmış kişinin anahtarı sıfırlanamaz.
	if code, _ := f.v3Call(t, "POST", base+"/reset-key", map[string]any{}); code != 409 {
		t.Fatalf("reset of paused person: %d", code)
	}

	// Sürdür: aynı anahtar yine çalışır.
	code, m = f.v3Call(t, "POST", base+"/enabled", map[string]any{"enabled": true})
	if code != 200 || m["enabled"] != true {
		t.Fatalf("resume: %d %v", code, m)
	}
	if got := f.h.apiStatus(t, key); got != 200 {
		t.Fatalf("resumed key rejected: %d", got)
	}
	// Gövdede enabled yoksa 400.
	if code, _ := f.v3Call(t, "POST", base+"/enabled", map[string]any{}); code != 400 {
		t.Fatalf("missing enabled: %d", code)
	}

	// Sil.
	code, m = f.v3Call(t, "DELETE", base, nil)
	if code != 200 || m["ok"] != true {
		t.Fatalf("delete: %d %v", code, m)
	}
	if findRow() != nil {
		t.Fatal("deleted person still listed")
	}
	if got := f.h.apiStatus(t, key); got != 401 {
		t.Fatalf("deleted key accepted: %d", got)
	}
	if code, _ := f.v3Call(t, "POST", base+"/reveal-key", map[string]any{}); code != 404 {
		t.Fatalf("reveal of deleted: %d", code)
	}
	if _, ok, _ := f.h.app.Store.Meta("person_key:" + id); ok {
		t.Fatal("stored key not removed on delete")
	}
	if code, _ := f.v3Call(t, "POST", base+"/enabled", map[string]any{"enabled": true}); code != 404 {
		t.Fatalf("deleted person re-enabled: %d", code)
	}
	if code, _ := f.v3Call(t, "POST", base+"/reset-key", map[string]any{}); code != 409 {
		t.Fatalf("reset of deleted person: %d", code)
	}
	if code, _ := f.v3Call(t, "DELETE", base, nil); code != 404 {
		t.Fatalf("second delete: %d", code)
	}
	// Satır geçmiş kayıtlar için durur.
	if p, ok, _ := f.h.app.Store.PersonByID(id); !ok || !p.Deleted || !p.Disabled {
		t.Fatalf("deleted row: %+v ok=%v", p, ok)
	}
	// Silinmiş kişi dışa aktarmada yer almaz.
	_, exp := f.v3Call(t, "GET", "/admin/api/config/export", nil)
	for _, p := range exp["people"].([]any) {
		if p.(map[string]any)["id"] == id {
			t.Fatal("deleted person exported")
		}
	}
}

func TestMasterCannotBePausedOrDeletedAndRevivedWhenDeleted(t *testing.T) {
	f := newModelCheckFixture(t)
	if code, m := f.v3Call(t, "POST", "/admin/api/people/master/enabled", map[string]any{"enabled": false}); code != 409 {
		t.Fatalf("pause master: %d %v", code, m)
	} else if s, _ := m["error"].(string); s == "" {
		t.Fatal("no error text for master pause")
	}
	if code, _ := f.v3Call(t, "POST", "/admin/api/people/master/enabled", map[string]any{"enabled": true}); code != 200 {
		t.Fatalf("resume master (no-op): %d", code)
	}
	if code, m := f.v3Call(t, "DELETE", "/admin/api/people/master", nil); code != 409 {
		t.Fatalf("delete master: %d %v", code, m)
	}
	if p, _, _ := f.h.app.Store.PersonByID("master"); p.Disabled || p.Deleted {
		t.Fatalf("master changed: %+v", p)
	}
	// 2.0.4'ten gelen silinmiş master: ensureMaster (anahtar görüntüleme) onu canlandırır.
	if err := f.h.app.Store.MarkPersonDeleted("master"); err != nil {
		t.Fatal(err)
	}
	code, m := f.v3Call(t, "POST", "/admin/api/master-key", map[string]any{})
	if code != 200 || m["api_key"] == "" {
		t.Fatalf("master-key after delete: %d %v", code, m)
	}
	if p, _, _ := f.h.app.Store.PersonByID("master"); p.Disabled || p.Deleted {
		t.Fatalf("master not revived: %+v", p)
	}
	if got := f.h.apiStatus(t, m["api_key"].(string)); got != 200 {
		t.Fatalf("revived master key rejected: %d", got)
	}
}

func TestChangeAdminPassword(t *testing.T) {
	f := newModelCheckFixture(t) // parola: pw-check-123
	login := func(pw string) (int, []*http.Cookie) {
		resp, err := http.Post(f.url+"/admin/api/login", "application/json", strings.NewReader(`{"password":"`+pw+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode, resp.Cookies()
	}
	// İkinci (başka) oturum.
	code, other := login("pw-check-123")
	if code != 200 {
		t.Fatalf("second login: %d", code)
	}
	meWith := func(cookies []*http.Cookie) int {
		resp, _ := adminDo(t, "GET", f.url+"/admin/api/me", nil, cookies, "")
		return resp.StatusCode
	}

	if code, _ := f.v3Call(t, "POST", "/admin/api/password", map[string]any{"current": "nope-nope-nope", "new": "brand-new-pass-1"}); code != 401 {
		t.Fatalf("wrong current: %d", code)
	}
	if code, _ := f.v3Call(t, "POST", "/admin/api/password", map[string]any{"current": "pw-check-123", "new": "short"}); code != 400 {
		t.Fatalf("too short: %d", code)
	}
	if code, _ := f.v3Call(t, "POST", "/admin/api/password", map[string]any{"current": "pw-check-123", "new": "pw-check-123"}); code != 400 {
		// 12 karakterlik aynı parola: eşitlik nedeniyle 400.
		t.Fatalf("same/short: %d", code)
	}
	if h, _, _ := f.h.app.Store.AdminHash(); !secure.VerifyPassword(h, "pw-check-123") {
		t.Fatal("failed attempts changed the password")
	}
	if meWith(other) != 200 {
		t.Fatal("other session dropped by a failed change")
	}

	code, m := f.v3Call(t, "POST", "/admin/api/password", map[string]any{"current": "pw-check-123", "new": "brand-new-pass-1"})
	if code != 200 || m["ok"] != true || m["relogin"] != nil {
		t.Fatalf("change: %d %v", code, m)
	}
	// Aynı (yeterince uzun) parola reddi.
	if code, _ := f.v3Call(t, "POST", "/admin/api/password", map[string]any{"current": "brand-new-pass-1", "new": "brand-new-pass-1"}); code != 400 {
		t.Fatalf("same long password: %d", code)
	}
	if c, _ := login("pw-check-123"); c != 401 {
		t.Fatalf("old password still logs in: %d", c)
	}
	if c, _ := login("brand-new-pass-1"); c != 200 {
		t.Fatalf("new password does not log in: %d", c)
	}
	if meWith(other) != 401 {
		t.Fatal("other session survived the password change")
	}
	if meWith(f.cookies) != 200 {
		t.Fatal("caller's own session was dropped")
	}
}

func TestDefaultTierChangesOnlyTier(t *testing.T) {
	f := newModelCheckFixture(t)
	snapshot := func() []byte {
		rt := f.h.app.Config().Routing // değer kopyası; yalnız DefaultTier boşaltılır
		rt.DefaultTier = ""
		b, _ := json.Marshal(rt)
		return b
	}
	versions := func() int {
		_, m := f.v3Call(t, "GET", "/admin/api/rules/versions", nil)
		v, _ := m["versions"].([]any)
		return len(v)
	}
	// Denetim: sayaç gerçekten sürüm sayıyor mu (yoksa 0 == 0 boş geçerdi).
	v0 := versions()
	_ = f.h.app.Store.SaveRules("{}", "test control")
	if versions() != v0+1 {
		t.Fatal("rule version counter does not observe SaveRules")
	}
	before, vBefore := snapshot(), versions()

	for _, bad := range []string{"", "gold", "EN-IYI", "best"} {
		if code, _ := f.v3Call(t, "PUT", "/admin/api/routing/default-tier", map[string]any{"tier": bad}); code != 400 {
			t.Fatalf("tier %q accepted: %d", bad, code)
		}
	}
	for _, tier := range []string{"en-iyi", "ekonomik", "dengeli"} {
		code, m := f.v3Call(t, "PUT", "/admin/api/routing/default-tier", map[string]any{"tier": tier})
		if code != 200 || m["ok"] != true || m["default_tier"] != tier {
			t.Fatalf("tier %s: %d %v", tier, code, m)
		}
		_, g := f.v3Call(t, "GET", "/admin/api/routing", nil)
		if got := g["routing"].(map[string]any)["default_tier"]; got != tier {
			t.Fatalf("GET routing default_tier = %v, want %s", got, tier)
		}
		if !bytes.Equal(before, snapshot()) {
			t.Fatal("routes/rules/lists changed by a default-tier update")
		}
	}
	if vAfter := versions(); vAfter != vBefore {
		t.Fatalf("rule versions changed: %d -> %d", vBefore, vAfter)
	}
}

func TestSharingOffEndpoint(t *testing.T) {
	f := newModelCheckFixture(t)
	if err := f.h.app.Update(func(c *config.Config) error {
		c.Sharing.Mode = "network"
		c.Sharing.Interface = "lo"
		c.Sharing.AllowedCIDRs = []string{"127.0.0.0/8"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peopleBefore, _ := f.h.app.Store.CountPeople(false)
	for i := 0; i < 2; i++ { // tekrarı zararsız
		code, m := f.v3Call(t, "POST", "/admin/api/sharing/off", nil)
		if code != 200 || m["ok"] != true || m["mode"] != "off" {
			t.Fatalf("sharing off #%d: %d %v", i, code, m)
		}
		if got := f.h.app.Config().Sharing.Mode; got != "off" {
			t.Fatalf("mode = %q", got)
		}
	}
	if n, _ := f.h.app.Store.CountPeople(false); n != peopleBefore {
		t.Fatalf("people changed: %d -> %d", peopleBefore, n)
	}
	// CSRF zorunlu.
	resp, _ := adminDo(t, "POST", f.url+"/admin/api/sharing/off", nil, f.cookies, "")
	if resp.StatusCode != 403 {
		t.Fatalf("sharing off without CSRF: %d", resp.StatusCode)
	}
}

// Terminalden kopyalanan parola çoğu zaman baştaki boşluk ya da satır sonuyla
// yapıştırılır; giriş bunu kabul etmeli, yanlış parolayı ise reddetmeli.
func TestAdminLoginToleratesSurroundingWhitespace(t *testing.T) {
	h := newHarness(t, opts{})
	const pw = "abc123-def456-ghi789-jklmnopqrstu"
	ad, _, _ := adminLogin(t, h, pw)
	try := func(sent string) int {
		body, _ := json.Marshal(map[string]string{"password": sent})
		resp, err := http.Post(ad.URL+"/admin/api/login", "application/json", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for _, sent := range []string{"  " + pw, pw + "\n", "\t" + pw + " \r\n"} {
		if code := try(sent); code != 200 {
			t.Fatalf("login with surrounding whitespace %q = %d, want 200", sent, code)
		}
	}
	if code := try("  " + pw + "x"); code != 401 {
		t.Fatalf("wrong password = %d, want 401", code)
	}
	if code := try("   "); code == 200 {
		t.Fatal("blank password must not log in")
	}
}
