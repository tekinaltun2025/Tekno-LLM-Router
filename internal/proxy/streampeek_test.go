package proxy

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func peek(s string) peekResult { return peekFirstEvent(strings.NewReader(s), peekLimit) }

func TestPeekOKEvents(t *testing.T) {
	cases := map[string]string{
		"openai":      "data: {\"id\":\"c\",\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n",
		"anthropic":   "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{}}\n\n",
		"done":        "data: [DONE]\n\n",
		"error null":  "data: {\"error\":null,\"choices\":[]}\n\n",
		"crlf":        "data: {\"choices\":[]}\r\n\r\n",
		"no trailing": "data: {\"choices\":[]}",
	}
	for name, in := range cases {
		pk := peek(in)
		if pk.Bad {
			t.Errorf("%s: hata sayıldı: %s", name, pk.Msg)
		}
		if string(pk.Prefix) != in {
			t.Errorf("%s: önek farklı: %q", name, pk.Prefix)
		}
	}
}

func TestPeekSkipsCommentsAndEmptyEvents(t *testing.T) {
	in := ": keepalive\n\n\n\n: another\n\ndata: {\"error\":{\"message\":\"boom\"}}\n\n"
	pk := peek(in)
	if !pk.Bad || pk.Msg != "boom" {
		t.Fatalf("yorumlardan sonraki hata olayı yakalanmalı: %+v", pk)
	}
	ok := peek(": hb\n\ndata: {\"choices\":[]}\n\ndata: {\"error\":{\"message\":\"later\"}}\n\n")
	if ok.Bad {
		t.Fatal("yalnız İLK anlamlı olay denetlenmeli")
	}
}

func TestPeekErrorShapes(t *testing.T) {
	cases := map[string]struct{ in, msg string }{
		"event error":     {"event: error\ndata: {\"message\":\"overloaded\"}\n\n", "overloaded"},
		"event error raw": {"event: error\ndata: plain failure\n\n", "plain failure"},
		"event error bos": {"event: error\n\n", "upstream stream error"},
		"top-level error": {"data: {\"error\":{\"message\":\"quota\",\"type\":\"x\"}}\n\n", "quota"},
		"type error":      {"event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}}\n\n", "Overloaded"},
		"type error only": {"data: {\"type\":\"error\",\"message\":\"nope\"}\n\n", "nope"},
		"openrouter":      {"data: {\"id\":\"g1\",\"error\":{\"code\":502,\"message\":\"or-upstream-down\"},\"choices\":[{\"index\":0,\"delta\":{\"content\":\"\"},\"finish_reason\":\"error\"}]}\n\n", "or-upstream-down"},
		"error no choice": {"data: {\"error\":\"str\"}\n\n", ""},
	}
	for name, c := range cases {
		pk := peek(c.in)
		if !pk.Bad {
			t.Errorf("%s: hata yakalanmadı", name)
			continue
		}
		if c.msg != "" && pk.Msg != c.msg {
			t.Errorf("%s: mesaj %q, beklenen %q", name, pk.Msg, c.msg)
		}
		if string(pk.Prefix) != c.in {
			t.Errorf("%s: önek eksik", name)
		}
	}
}

func TestPeekEmptyStream(t *testing.T) {
	for _, in := range []string{"", ": only comments\n\n", "\n\n\n"} {
		pk := peek(in)
		if !pk.Bad || pk.ReadErr != nil {
			t.Errorf("%q: olaysız biten akış başarısız sayılmalı: %+v", in, pk)
		}
		if string(pk.Prefix) != in {
			t.Errorf("%q: önek farklı", in)
		}
	}
}

type errReader struct {
	data string
	err  error
	done bool
}

func (e *errReader) Read(p []byte) (int, error) {
	if !e.done && e.data != "" {
		e.done = true
		return copy(p, e.data), nil
	}
	return 0, e.err
}

func TestPeekReadError(t *testing.T) {
	boom := errors.New("connection reset")
	pk := peekFirstEvent(&errReader{data: ": hb\n\ndata: {\"cho", err: boom}, peekLimit)
	if !pk.Bad || !errors.Is(pk.ReadErr, boom) {
		t.Fatalf("okuma hatası başarısız sayılmalı ve iletilmeli: %+v", pk)
	}
	if string(pk.Prefix) != ": hb\n\ndata: {\"cho" {
		t.Fatalf("önek: %q", pk.Prefix)
	}
}

func TestPeekLimit(t *testing.T) {
	// Yalnız yorum satırları, sınıra kadar tam olay çıkmaz: sorun yok sayılır.
	in := strings.Repeat(": keepalive keepalive keepalive\n\n", 5000)
	pk := peekFirstEvent(strings.NewReader(in), 1000)
	if pk.Bad {
		t.Fatalf("sınırda sorun yok sayılmalı: %+v", pk)
	}
	if len(pk.Prefix) != 1000 || string(pk.Prefix) != in[:1000] {
		t.Fatalf("önek %d bayt", len(pk.Prefix))
	}
	// 64 KB'den büyük tek olay: tam olay çıkmadı, ok.
	big := "data: {\"choices\":[],\"x\":\"" + strings.Repeat("a", 70<<10) + "\"}\n\n"
	pk = peek(big)
	if pk.Bad || len(pk.Prefix) != peekLimit {
		t.Fatalf("64 KB sınırı: bad=%v len=%d", pk.Bad, len(pk.Prefix))
	}
	// Sınırın içinde biten hata olayı yine yakalanır.
	pk = peekFirstEvent(strings.NewReader(strings.Repeat(": c\n\n", 100)+"data: {\"error\":{\"message\":\"e\"}}\n\n"), 4096)
	if !pk.Bad {
		t.Fatal("sınır içindeki hata kaçtı")
	}
}

func TestPeekPrefixReplaysToByteIdentical(t *testing.T) {
	in := ": hb\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\ndata: {\"choices\":[]}\n\ndata: [DONE]\n\n"
	// Küçük parçalarla okuyan kaynak: önek + kalan gövde orijinale eşit olmalı.
	src := io.Reader(&oneByte{s: in})
	pk := peekFirstEvent(src, peekLimit)
	if pk.Bad {
		t.Fatalf("beklenmeyen hata: %+v", pk)
	}
	rest, _ := io.ReadAll(src)
	if string(pk.Prefix)+string(rest) != in {
		t.Fatalf("önek+kalan orijinale eşit değil")
	}
}

type oneByte struct {
	s string
	i int
}

func (o *oneByte) Read(p []byte) (int, error) {
	if o.i >= len(o.s) {
		return 0, io.EOF
	}
	p[0] = o.s[o.i]
	o.i++
	return 1, nil
}
