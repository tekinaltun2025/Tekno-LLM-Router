package config

import (
	"regexp"
	"strings"

	"github.com/tekinaltun/llm-router/internal/core"
)

// Model adından girdi yeteneği tahmini. Keşifle gelen modellerin yetenek
// listesi yalnız text/tools içerdiği için görselli, sesli ya da PDF'li istekler
// onları "yetenek uyumsuz" diye eliyordu. Tahmin yalnız eklemek içindir: elle
// kaldırılan yetenek geri gelmez (bkz. Normalize'daki tek seferlik geçiş) ve
// yanlış tahmin ayarlar sayfasındaki "Yetenekler" sütunundan düzeltilir.
var (
	reMediaVision = regexp.MustCompile(`vision|(^|[^a-z0-9])vl([^a-z0-9]|$)|llava|pixtral|minicpm[-_ ]?v|internvl|moondream|omni|gpt-4o|gpt-4\.1|gpt-5|gpt-6|claude|gemini|llama[-_ ]?4`)
	reMediaAudio  = regexp.MustCompile(`omni|audio|voxtral|gemini`)
	reMediaVideo  = regexp.MustCompile(`omni|gemini`)
	reMediaPDF    = regexp.MustCompile(`claude|gemini|gpt-4o|gpt-4\.1|gpt-5|gpt-6`)
	// Konuşma sentezi (TTS) modelleri metin alır, ses üretir: ses girdisi sayılmaz.
	reMediaTTS = regexp.MustCompile(`(^|[^a-z0-9])tts([^a-z0-9]|$)`)
)

// InferMediaCaps, model kimliği + görünen addan vision/audio/video/pdf
// yeteneklerini tahmin eder (küçük harfe çevrilmiş ada bakar).
func InferMediaCaps(name string) []string {
	n := strings.ToLower(name)
	var out []string
	if reMediaVision.MatchString(n) {
		out = append(out, core.CapVision)
	}
	if reMediaAudio.MatchString(n) && !reMediaTTS.MatchString(n) {
		out = append(out, core.CapAudio)
	}
	if reMediaVideo.MatchString(n) {
		out = append(out, core.CapVideo)
	}
	if reMediaPDF.MatchString(n) {
		out = append(out, core.CapPDF)
	}
	return out
}

// UnionCaps, mevcut listeye eksik yetenekleri ekler; her zaman yeni dilim
// döndürür (paylaşılan dilimler bozulmaz) ve sırayı korur.
func UnionCaps(have []string, add ...string) []string {
	out := append([]string(nil), have...)
	for _, a := range add {
		found := false
		for _, h := range out {
			if h == a {
				found = true
				break
			}
		}
		if !found {
			out = append(out, a)
		}
	}
	return out
}

// inferModelCaps, katalog satırı için tahmini yetenekleri verir. Claude Code
// köprüsü yalnız metin okur; ad "claude" içerse de ona girdi ortamı eklenmez.
func inferModelCaps(m core.Model) []string {
	if m.ProviderID == "claudecode" {
		return nil
	}
	return InferMediaCaps(m.ID + " " + m.DisplayName)
}

// ensureMediaCaps, Version < 2 olan yapılandırmalardaki tüm modellere adından
// tahmin edilen girdi yeteneklerini ekler (tek seferlik; Normalize çağırır).
func (c *Config) ensureMediaCaps() {
	for i := range c.Models {
		m := &c.Models[i]
		m.Capabilities = UnionCaps(m.Capabilities, inferModelCaps(*m)...)
	}
}
