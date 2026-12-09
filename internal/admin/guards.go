package admin

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/guard"
)

// providerIDRe: sağlayıcı kimliği (URL yolu, anahtar kasası ve onay anahtarında kullanılır).
var providerIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// decodeLimit, gövdeyi en çok n bayta kadar okuyup çözer (giriş gibi küçük uçlar için).
func decodeLimit(r *http.Request, v any, n int64) error {
	r.Body = http.MaxBytesReader(nil, r.Body, n)
	return json.NewDecoder(r.Body).Decode(v)
}

func trimURL(s string) string { return strings.TrimRight(strings.TrimSpace(s), "/") }

// providerAddrs, sağlayıcının istek gönderebileceği (boş olmayan) adreslerini döner.
func providerAddrs(p config.Provider) []string {
	var out []string
	for _, a := range []string{p.BaseURL, p.OpenAIBaseURL, p.AnthropicBaseURL} {
		if trimURL(a) != "" {
			out = append(out, trimURL(a))
		}
	}
	return out
}

func addrsChanged(old, p config.Provider) bool {
	return trimURL(old.BaseURL) != trimURL(p.BaseURL) ||
		trimURL(old.OpenAIBaseURL) != trimURL(p.OpenAIBaseURL) ||
		trimURL(old.AnthropicBaseURL) != trimURL(p.AnthropicBaseURL)
}

// providerChangeMode, providerChangeError'ın hangi kuralları uygulayacağını seçer.
type providerChangeMode int

const (
	// modeEdit: arayüzden kaydetme (putProviders/putConfig). Yeni ve etkin özel
	// sağlayıcı, etkinleştirme ve adres değişimi için "sına ve onayla" aranır.
	modeEdit providerChangeMode = iota
	// modeImport: yedek içe aktarma. Yeni sağlayıcıya (bu makinede anahtarı yok)
	// onay aranmaz; mevcut ve anahtarı kayıtlı sağlayıcının adresi değişiyorsa aranır.
	modeImport
)

// providerChangeError, bir sağlayıcının kaydedilmesinden önceki ortak adres/onay
// denetimidir (putProviders, putConfig ve içe aktarma aynı kuralı kullanır).
// Ağ aramaları (DNS) yaptığı için yapılandırma kilidi tutulurken ÇAĞRILMAMALIDIR.
func (s *Server) providerChangeError(old config.Provider, exists bool, p config.Provider, mode providerChangeMode) error {
	changed := !exists || addrsChanged(old, p) || (exists && old.Kind != p.Kind)

	// Adres güvenliği (SSRF/özel ağ): özel sağlayıcıda etkinse her zaman,
	// diğerlerinde adres değiştiyse zorunlu.
	if changed || (p.Kind == "custom" && p.Enabled) {
		for _, a := range providerAddrs(p) {
			if err := guard.ValidateUpstreamURL(a, p.AllowPrivate); err != nil {
				return fmt.Errorf("address rejected: %w", err)
			}
		}
	}
	if p.Kind != "custom" {
		return nil
	}

	need := false
	switch mode {
	case modeEdit:
		baseChanged := exists && (addrsChanged(old, p) || old.Kind != "custom")
		need = baseChanged || (p.Enabled && (!exists || !old.Enabled || old.Kind != "custom"))
	case modeImport:
		need = exists && (addrsChanged(old, p) || old.Kind != "custom") && s.App.Registry.HasSecret(old)
	}
	if !need {
		return nil
	}
	// Onay, sınanan adrese verilir; ayrı verilmiş biçim adresleri de onaylı olmalıdır.
	if !s.isApproved(p.ID, p.BaseURL) {
		return fmt.Errorf("custom provider address must be tested and approved first")
	}
	for _, a := range []string{p.OpenAIBaseURL, p.AnthropicBaseURL} {
		a = trimURL(a)
		if a == "" || a == trimURL(p.BaseURL) {
			continue
		}
		if exists && (a == trimURL(old.OpenAIBaseURL) || a == trimURL(old.AnthropicBaseURL)) {
			continue // değişmemiş
		}
		if !s.isApproved(p.ID, a) {
			return fmt.Errorf("custom provider address must be tested and approved first")
		}
	}
	return nil
}

// checkProviderSet, yeni sağlayıcı listesinin her öğesini mevcut yapılandırmaya karşı denetler.
func (s *Server) checkProviderSet(cur *config.Config, next []config.Provider, mode providerChangeMode) error {
	have := map[string]config.Provider{}
	for _, p := range cur.Providers {
		have[p.ID] = p
	}
	for _, p := range next {
		old, exists := have[p.ID]
		if err := s.providerChangeError(old, exists, p, mode); err != nil {
			return fmt.Errorf("provider %s: %w", p.ID, err)
		}
	}
	return nil
}

// dropOrphanSecrets, yapılandırmada artık olmayan sağlayıcıların anahtarını ve
// onaylarını siler: aynı kimlikle yeniden eklenecek bir sağlayıcıya sızmasın.
func (s *Server) dropOrphanSecrets(before, after []config.Provider) {
	keep := map[string]bool{}
	for _, p := range after {
		keep[p.ID] = true
	}
	for _, p := range before {
		if !keep[p.ID] {
			s.App.Registry.DeleteSecret(p.ID)
			s.clearApprovals(p.ID)
		}
	}
}

// checkConnect, köprünün yalnız yerel adreste dinlemesini sağlar.
func checkConnect(c config.Connect) error {
	if c.ListenHost != "" && c.ListenHost != "127.0.0.1" {
		return fmt.Errorf("connect bridge must listen on 127.0.0.1")
	}
	return nil
}

// checkSharing, paylaşım ayarının putSharing ile aynı kurallarını uygular.
// activePeople: paylaşım için sayılacak etkin kişi sayısı.
func checkSharing(sh config.Sharing, activePeople int) error {
	if sh.Mode != "off" && sh.Mode != "network" && sh.Mode != "internet" {
		return fmt.Errorf("mode must be off, network or internet")
	}
	if sh.Mode != "off" && activePeople == 0 {
		return fmt.Errorf("sharing cannot be enabled without at least one person key (H2)")
	}
	if sh.Mode == "network" {
		if sh.Interface == "" {
			return fmt.Errorf("network mode needs a network interface")
		}
		if _, err := net.InterfaceByName(sh.Interface); err != nil {
			return fmt.Errorf("network interface not found: %s", sh.Interface)
		}
	}
	if sh.Mode == "internet" {
		if sh.Tunnel.Provider == "none" || sh.Tunnel.Provider == "" {
			return fmt.Errorf("internet mode needs a tunnel provider (tailscale, cloudflare or custom)")
		}
		if sh.Tunnel.Provider == "cloudflare" && sh.Tunnel.PublicHost == "" {
			return fmt.Errorf("cloudflare mode needs a public hostname")
		}
	}
	if sh.TLSEnabled {
		if sh.TLSCertFile == "" || sh.TLSKeyFile == "" {
			return fmt.Errorf("TLS needs certificate and key files")
		}
		if _, err := os.Stat(sh.TLSCertFile); err != nil {
			return fmt.Errorf("certificate file not readable")
		}
		if _, err := os.Stat(sh.TLSKeyFile); err != nil {
			return fmt.Errorf("key file not readable")
		}
	}
	return nil
}

// pruneModel, kaldırılan modeli tüm özel yönlendirmelerden ve eski kural
// zincirlerinden temizler; çıkarıldığı özel yönlendirme adlarını döner.
func pruneModel(c *config.Config, id string) []string { return c.PruneModelRefs(id) }
