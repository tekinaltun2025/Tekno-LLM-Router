package provider

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/tekinaltun/llm-router/internal/config"
)

// ApplySessionHeader, sağlayıcının istediği konuşma kimliği başlığını isteğe ekler.
// Ad SessionHeader alanından, o boşsa CommandCode adresi için sabit addan gelir.
// Önceden konmuş değer ezilmez; anahtar boşsa rastgele değer üretilir.
func ApplySessionHeader(req *http.Request, p config.Provider, key string) {
	name := p.SessionHeader
	if name == "" && strings.EqualFold(req.URL.Hostname(), "api.commandcode.ai") {
		// CommandCode, 2026-12-23'ten sonra bu başlık olmadan 400 session_id_required döner.
		name = "CommandCode-Session-Id"
	}
	if name == "" || req.Header.Get(name) != "" {
		return
	}
	notPrintable := func(r rune) bool { return r < 0x20 || r > 0x7e }
	if key == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		h := hex.EncodeToString(b)
		key = h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
	} else if len(key) > 256 || strings.ContainsFunc(key, notPrintable) {
		sum := sha256.Sum256([]byte(key))
		key = "h-" + hex.EncodeToString(sum[:])[:32]
	}
	req.Header.Set(name, key)
}
