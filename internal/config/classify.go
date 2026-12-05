package config

import (
	"regexp"
	"strings"
)

var (
	reBest = regexp.MustCompile(`\b(opus|fable|astra|ultra|max\b|max-|prime|wonder|savant|nemotron 3 ultra|k3\b|k3\.1|large 4)`)
	reFast = regexp.MustCompile(`\b(flash|flashx|lite|mini|nano|haiku|fast|highspeed|ultrafast|turbo|small|contributor|ember|27b)\b`)
	// Ekonomik ipuçları, diğer kurallardan ÖNCE uygulanır.
	reCheap = regexp.MustCompile(`\b(haiku|mini|nano|lite|flash|flashx|small|contributor|ember|free|economy|turbo)\b`)
	reMid   = regexp.MustCompile(`\b(sonnet|plus|sol|carbon|argon|neon|codex|step 5|m3|m4|glm-5|glm-5\.3|qwen 3\.8 max|qwen 3\.7 max|qwen 4 max|kimi k3|kimi k2\.7 code|deepseek v4 pro)\b`)
)

// classifyModel, model kimliğine/adına bakarak yetenek (kalite) ve hız
// kademesini tahmin eder. Amaç, sağlayıcıdan keşfedilen modellerin hepsini
// "temel" saymak yerine isimlendirme hiyerarşisine göre ayırmak:
//
//	en-iyi   : pro / max / ultra / opus / fable / astra / prime / spark / heavy
//	dengeli  : sonnet / plus / turbo / medium / sol / carbon / pro (code modelleri)
//	ekonomik : flash / lite / mini / haiku / nano / contributor / free / small
func ClassifyModel(name string) (quality, speed string) {
	n := strings.ToLower(name)

	switch {
	case reCheap.MatchString(n):
		quality = TierEconomyName
	case reBest.MatchString(n):
		quality = TierBestName
	case reMid.MatchString(n):
		quality = TierBalancedName
	default:
		quality = TierEconomyName
	}
	// Ölçülmüş hız etiketi yoksa ad ipucundan türetilir.
	switch {
	case strings.Contains(n, "ultrafast") || strings.Contains(n, "highspeed") || strings.Contains(n, "flash") || strings.Contains(n, "lite") || strings.Contains(n, "mini") || strings.Contains(n, "nano"):
		speed = "fast"
	case strings.Contains(n, "pro") && !strings.Contains(n, "flash"):
		speed = "normal"
	default:
		speed = "normal"
	}
	// En iyi kademedeki modeller genelde daha yavaştır; açıkça hızlı değilse.
	if quality == TierBestName && !reFast.MatchString(n) {
		speed = "slow"
	}
	return quality, speed
}

// Model kademe adları (core ile aynı; import döngüsünü önlemek için burada).
const (
	TierEconomyName  = "ekonomik"
	TierBalancedName = "dengeli"
	TierBestName     = "en-iyi"
)
