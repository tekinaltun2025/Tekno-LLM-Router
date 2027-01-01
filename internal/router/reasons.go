package router

import (
	"fmt"
	"sort"
	"strings"
)

// NoCandidateError, hiçbir model sert süzgeçleri geçemediğinde döner. Error tam listeyi,
// Summarize(Rejected) istemciye verilecek kısa nedeni üretir.
type NoCandidateError struct{ Rejected []string }

func (e *NoCandidateError) Error() string {
	return ErrNoCandidate.Error() + ": " + strings.Join(e.Rejected, "; ")
}

func (e *NoCandidateError) Unwrap() error { return ErrNoCandidate }

// reasonLabels: eleme metninde geçen parça -> kısa etiket (sıra önemlidir).
var reasonLabels = []struct{ part, label string }{
	{"disabled", "kapalı"}, {"kapalı", "kapalı"},
	{"context", "bağlam aşıldı"}, {"bağlam", "bağlam aşıldı"},
	{"unhealthy", "beklemede"}, {"sağlıksız", "beklemede"},
	{"capability", "yetenek uyumsuz"}, {"yetenek", "yetenek uyumsuz"},
	{"not in catalog", "katalogda yok"}, {"katalogda yok", "katalogda yok"},
	{"price ceiling", "fiyat tavanı"}, {"fiyat tavanı", "fiyat tavanı"},
	{"sensitive", "hassas veri"}, {"hassas", "hassas veri"},
	{"yalnız ücretsiz", "ücretli (yalnız ücretsiz)"},
	{"free", "ücretsiz hesaba kapalı"}, {"quality", "kalite altı"},
	{"allow", "izinsiz"}, {"denied", "izinsiz"}, {"izin", "izinsiz"}, {"yasak", "izinsiz"},
}

// ReasonCounts, eleme listesini etiket başına sayar. Model ve sağlayıcı adı taşımaz.
func ReasonCounts(rejected []string) map[string]int {
	out := map[string]int{}
	for _, r := range rejected {
		_, why, ok := strings.Cut(r, ": ")
		if !ok {
			continue
		}
		label := "diğer"
		// "misafire kapalı" sağlayıcı kapalı değildir: önce ona bakılır.
		if strings.Contains(why, "misafire") {
			label = "ücretsiz hesaba kapalı"
		} else {
			for _, x := range reasonLabels {
				if strings.Contains(why, x.part) {
					label = x.label
					break
				}
			}
		}
		out[label]++
	}
	return out
}

// FormatCounts, "64 kapalı, 21 bağlam aşıldı" biçiminde yazar (çoktan aza).
func FormatCounts(counts map[string]int) string {
	labels := make([]string, 0, len(counts))
	for l := range counts {
		labels = append(labels, l)
	}
	sort.Slice(labels, func(i, j int) bool {
		if counts[labels[i]] != counts[labels[j]] {
			return counts[labels[i]] > counts[labels[j]]
		}
		return labels[i] < labels[j]
	})
	parts := make([]string, len(labels))
	for i, l := range labels {
		parts[i] = fmt.Sprintf("%d %s", counts[l], l)
	}
	return strings.Join(parts, ", ")
}
