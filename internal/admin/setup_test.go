package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tekinaltun/llm-router/internal/guard"
	"github.com/tekinaltun/llm-router/internal/secure"
)

// gatedHandler, sunucuya yönetim dinleyicisindeki gibi yalnız loopback kabul eden geçidi takar.
func gatedHandler(t *testing.T, srv *Server) http.Handler {
	t.Helper()
	g, err := guard.NewGate([]string{"127.0.0.1:8788"}, []string{"http://127.0.0.1:8788"}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	srv.SetGate(g)
	return srv.Handler()
}

const setupPW = "ilk-kurulum-parolasi-1"

func setupCall(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8788"
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// İlk kurulum: parola yokken durum "required", kısa parola 400, geçerli parola oturum açar;
// ikinci kurulum 409; giriş yeni parolayla çalışır.
func TestSetupFirstRunFlow(t *testing.T) {
	app, srv := testApp(t)
	h := gatedHandler(t, srv)

	if rec := setupCall(t, h, "GET", "/admin/api/setup", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"required":true`) {
		t.Fatalf("durum: %d %s", rec.Code, rec.Body)
	}
	// Parola yokken giriş ve parola değiştirme 409 "setup required" der (500 değil).
	if rec := setupCall(t, h, "POST", "/admin/api/login", `{"password":"herhangi-bir-parola"}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), "setup_required") {
		t.Fatalf("parolasız giriş: %d %s", rec.Code, rec.Body)
	}
	if rec := setupCall(t, h, "POST", "/admin/api/setup", `{"password":"kisa"}`); rec.Code != 400 {
		t.Fatalf("kısa parola: %d", rec.Code)
	}
	if rec := setupCall(t, h, "POST", "/admin/api/setup", `{}`); rec.Code != 400 {
		t.Fatalf("boş parola: %d", rec.Code)
	}
	if _, ok, _ := app.Store.AdminHash(); ok {
		t.Fatal("geçersiz kurulumlar parola yazmamalıydı")
	}

	rec := setupCall(t, h, "POST", "/admin/api/setup", `{"password":"`+setupPW+`"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"csrf"`) {
		t.Fatalf("kurulum: %d %s", rec.Code, rec.Body)
	}
	var cookie string
	for _, c := range rec.Result().Cookies() {
		if c.Name == "llmr_admin" {
			cookie = c.Value
		}
	}
	if cookie == "" {
		t.Fatal("kurulum oturum çerezi vermeli")
	}
	if hash, ok, _ := app.Store.AdminHash(); !ok || !secure.VerifyPassword(hash, setupPW) {
		t.Fatal("parola özeti yazılmadı ya da yanlış")
	}
	if rec := setupCall(t, h, "GET", "/admin/api/setup", ""); !strings.Contains(rec.Body.String(), `"required":false`) {
		t.Fatalf("kurulumdan sonra durum: %s", rec.Body)
	}
	// İkinci kurulum parolayı ele geçiremez.
	if rec := setupCall(t, h, "POST", "/admin/api/setup", `{"password":"baska-bir-parola-99"}`); rec.Code != 409 {
		t.Fatalf("ikinci kurulum: %d", rec.Code)
	}
	if hash, _, _ := app.Store.AdminHash(); !secure.VerifyPassword(hash, setupPW) {
		t.Fatal("ikinci kurulum parolayı değiştirmemeliydi")
	}
	if rec := setupCall(t, h, "POST", "/admin/api/login", `{"password":"`+setupPW+`"}`); rec.Code != 200 {
		t.Fatalf("yeni parolayla giriş: %d %s", rec.Code, rec.Body)
	}
	// Kurulumun verdiği oturum geçerli; me "setup_required:false" der.
	req := httptest.NewRequest("GET", "/admin/api/me", nil)
	req.Host = "127.0.0.1:8788"
	req.RemoteAddr = "127.0.0.1:50000"
	req.AddCookie(&http.Cookie{Name: "llmr_admin", Value: cookie})
	mrec := httptest.NewRecorder()
	h.ServeHTTP(mrec, req)
	if mrec.Code != 200 || !strings.Contains(mrec.Body.String(), `"setup_required":false`) {
		t.Fatalf("me: %d %s", mrec.Code, mrec.Body)
	}
}

// Parola yokken me ve parola değiştirme: me yalnız yerel jetonla açılabilir; parola
// değiştirme 409 verir. Var olan kurulumda (yükseltme) kurulum ucu hiçbir şeyi değiştirmez.
func TestSetupNeverTouchesExistingPassword(t *testing.T) {
	app, srv := testApp(t)
	h := gatedHandler(t, srv)
	hash, err := secure.HashPassword("eski-kurulum-parolasi-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Store.SetAdminHash(hash); err != nil {
		t.Fatal(err)
	}
	if rec := setupCall(t, h, "GET", "/admin/api/setup", ""); !strings.Contains(rec.Body.String(), `"required":false`) {
		t.Fatalf("var olan parola: %s", rec.Body)
	}
	if rec := setupCall(t, h, "POST", "/admin/api/setup", `{"password":"saldirgan-parolasi-1"}`); rec.Code != 409 {
		t.Fatalf("var olan kurulumda setup: %d", rec.Code)
	}
	if got, _, _ := app.Store.AdminHash(); got != hash {
		t.Fatal("var olan parola değişti")
	}
}

func TestChangePasswordWithoutPasswordIs409(t *testing.T) {
	_, srv := testApp(t)
	// withAuth'u atlayıp işleyiciyi doğrudan çağırır.
	req := httptest.NewRequest("POST", "/admin/api/password", strings.NewReader(`{"current":"a","new":"b-b-b-b-b-b-b-b"}`))
	rec := httptest.NewRecorder()
	srv.changePassword(rec, req, sessionCtx{})
	if rec.Code != 409 {
		t.Fatalf("parolasız değiştirme: %d %s", rec.Code, rec.Body)
	}
}

// İki eşzamanlı kurulumdan tam biri kazanır.
func TestSetupConcurrentOnlyOneWins(t *testing.T) {
	app, srv := testApp(t)
	h := gatedHandler(t, srv)
	const n = 8
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			pw := strings.Repeat(string(rune('a'+i)), 14)
			codes[i] = setupCall(t, h, "POST", "/admin/api/setup", `{"password":"`+pw+`"}`).Code
		}(i)
	}
	wg.Wait()
	ok, conflict := 0, 0
	for _, c := range codes {
		switch c {
		case 200:
			ok++
		case 409:
			conflict++
		default:
			t.Fatalf("beklenmeyen kod: %v", codes)
		}
	}
	if ok != 1 || conflict != n-1 {
		t.Fatalf("tam bir kurulum başarılı olmalı: %v", codes)
	}
	if _, has, _ := app.Store.AdminHash(); !has {
		t.Fatal("parola yazılmadı")
	}
}

// Başka bir siteden (yabancı Origin) ya da yanlış Host'la kurulum yapılamaz.
func TestSetupRejectsForeignOriginAndHost(t *testing.T) {
	app, srv := testApp(t)
	h := gatedHandler(t, srv)
	req := httptest.NewRequest("POST", "/admin/api/setup", strings.NewReader(`{"password":"`+setupPW+`"}`))
	req.Host = "127.0.0.1:8788"
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Origin", "https://kotu.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("yabancı Origin: %d", rec.Code)
	}
	req = httptest.NewRequest("POST", "/admin/api/setup", strings.NewReader(`{"password":"`+setupPW+`"}`))
	req.Host = "kotu.example"
	req.RemoteAddr = "127.0.0.1:50000"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 421 {
		t.Fatalf("yabancı Host: %d", rec.Code)
	}
	if _, ok, _ := app.Store.AdminHash(); ok {
		t.Fatal("reddedilen istekler parola yazmamalı")
	}
}

// En az uzunluk 6 karakterdir: 5 karakter reddedilir, 6 karakter kabul edilir (karakter = rune).
func TestSetupMinimumLengthIsSix(t *testing.T) {
	_, srv := testApp(t)
	h := gatedHandler(t, srv)
	if rec := setupCall(t, h, "POST", "/admin/api/setup", `{"password":"abcde"}`); rec.Code != 400 {
		t.Fatalf("5 karakter: %d", rec.Code)
	}
	if rec := setupCall(t, h, "POST", "/admin/api/setup", `{"password":"çğışöü"}`); rec.Code != 200 {
		t.Fatalf("6 karakter (rune): %d %s", rec.Code, rec.Body)
	}
}
