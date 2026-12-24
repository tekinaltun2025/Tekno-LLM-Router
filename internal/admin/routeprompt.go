package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/core"
)

const promptChunk = 200

// pickSelector, istemden model seçecek modeli belirler: istenen kimlik, yoksa
// abonelik köprüsü, yoksa anahtarı olan en kaliteli etkin model.
func (s *Server) pickSelector(cfg *config.Config, want string) (core.Model, bool) {
	ok := func(m core.Model) bool {
		p, found := cfg.Provider(m.ProviderID)
		if !found || !p.Enabled || !m.Enabled {
			return false
		}
		return p.AuthStyle == "none" || s.App.Registry.HasSecret(p)
	}
	if want != "" {
		if m, found := cfg.Model(want); found && ok(m) {
			return m, true
		}
	}
	rank := func(m core.Model) int {
		r := 10 * core.QualityRank(m.Quality)
		if m.ProviderID == "claudecode" {
			r += 5
		}
		return r
	}
	var best core.Model
	have := false
	for _, m := range cfg.Models {
		if !ok(m) {
			continue
		}
		if !have || rank(m) > rank(best) {
			best, have = m, true
		}
	}
	return best, have
}

func modelLine(m core.Model) string {
	price := "?"
	if m.Free {
		price = "ücretsiz"
	} else if m.Price.InputPerMTok > 0 || m.Price.OutputPerMTok > 0 {
		price = fmt.Sprintf("$%g/$%g", m.Price.InputPerMTok, m.Price.OutputPerMTok)
	} else {
		price = "ücretsiz/abonelik"
	}
	window := "bilinmiyor"
	if m.ContextWindow > 0 {
		window = fmt.Sprintf("%d", m.ContextWindow)
	}
	return fmt.Sprintf("%s | %s | kalite=%s hız=%s fiyat(1M)=%s bağlam=%s | %s",
		m.ID, m.DisplayName, m.Quality, m.Speed, price, window, strings.Join(m.Capabilities, ","))
}

func parseIDArray(text string) []string {
	i, j := strings.Index(text, "["), strings.LastIndex(text, "]")
	if i < 0 || j <= i {
		return nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(text[i:j+1]), &ids); err != nil {
		return nil
	}
	return ids
}

// promptSpec, serbest metin tarifin yapısal karşılığıdır; kesin süzme ve sıralama kodla yapılır.
type promptSpec struct {
	Summary       string   `json:"summary"`
	IncludeKinds  []string `json:"include_kinds"` // paid | free | subscription (boş = hepsi)
	MinPrice      float64  `json:"min_price"`     // 1M token başına (giriş+çıkış)/2, USD
	MaxPrice      float64  `json:"max_price"`     // 0 = sınır yok
	Providers     []string `json:"providers"`
	ExclProviders []string `json:"exclude_providers"`
	Speed         []string `json:"speed"`
	Quality       []string `json:"quality"`
	MinContext    int      `json:"min_context"`
	Capabilities  []string `json:"capabilities"`
	NameAny       []string `json:"name_any"`
	NameNone      []string `json:"name_none"`
	Sort          string   `json:"sort"` // cheapest|priciest|fastest|best|context|none
	Limit         int      `json:"limit"`
	Subjective    string   `json:"subjective"` // sayıyla ölçülemeyen ölçüt (örn. "kod yazmada başarılı")
}

func parseJSONObject(text string, v any) bool {
	i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if i < 0 || j <= i {
		return false
	}
	return json.Unmarshal([]byte(text[i:j+1]), v) == nil
}

func avgPriceOf(m core.Model) float64 {
	if m.Free {
		return 0
	}
	return (m.Price.InputPerMTok + m.Price.OutputPerMTok) / 2
}

func kindOf(m core.Model) string {
	if m.Free {
		return "free"
	}
	if m.ProviderID == "claudecode" || m.ProviderID == "lmstudio" {
		return "subscription"
	}
	if avgPriceOf(m) == 0 {
		return "free"
	}
	return "paid"
}

func anyContains(hay string, needles []string) bool {
	for _, n := range needles {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" && strings.Contains(hay, n) {
			return true
		}
	}
	return false
}

func inList(v string, list []string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), v) {
			return true
		}
	}
	return false
}

func (sp promptSpec) match(m core.Model, prov config.Provider) bool {
	if len(sp.IncludeKinds) > 0 && !inList(kindOf(m), sp.IncludeKinds) {
		return false
	}
	a := avgPriceOf(m)
	if sp.MinPrice > 0 && a < sp.MinPrice {
		return false
	}
	if sp.MaxPrice > 0 && a > sp.MaxPrice {
		return false
	}
	phay := strings.ToLower(prov.ID + " " + prov.Name)
	if len(sp.Providers) > 0 && !anyContains(phay, sp.Providers) {
		return false
	}
	if anyContains(phay, sp.ExclProviders) {
		return false
	}
	if len(sp.Speed) > 0 && !inList(m.Speed, sp.Speed) {
		return false
	}
	if len(sp.Quality) > 0 && !inList(m.Quality, sp.Quality) {
		return false
	}
	if sp.MinContext > 0 && m.ContextWindow > 0 && m.ContextWindow < int64(sp.MinContext) {
		return false
	}
	for _, c := range sp.Capabilities {
		has := false
		for _, mc := range m.Capabilities {
			if strings.EqualFold(mc, c) {
				has = true
			}
		}
		if !has {
			return false
		}
	}
	hay := strings.ToLower(m.ID + " " + m.DisplayName)
	if len(sp.NameAny) > 0 && !anyContains(hay, sp.NameAny) {
		return false
	}
	return !anyContains(hay, sp.NameNone)
}

func sortModels(ms []core.Model, how string) {
	speed := func(m core.Model) int { return map[string]int{"fast": 0, "normal": 1, "slow": 2}[m.Speed] }
	qual := func(m core.Model) int { return core.QualityRank(m.Quality) }
	sort.SliceStable(ms, func(i, j int) bool {
		a, b := ms[i], ms[j]
		switch how {
		case "cheapest":
			return avgPriceOf(a) < avgPriceOf(b)
		case "priciest":
			return avgPriceOf(a) > avgPriceOf(b)
		case "fastest":
			if speed(a) != speed(b) {
				return speed(a) < speed(b)
			}
			return avgPriceOf(a) < avgPriceOf(b)
		case "best":
			if qual(a) != qual(b) {
				return qual(a) > qual(b)
			}
			return avgPriceOf(a) < avgPriceOf(b)
		case "context":
			return a.ContextWindow > b.ContextWindow
		}
		return a.ID < b.ID
	})
}

func (s *Server) suggestRouteModels(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var body struct {
		Route    string `json:"route"`
		Prompt   string `json:"prompt"`
		Selector string `json:"selector"`
		Replace  bool   `json:"replace"`
	}
	if err := decode(r, &body); err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	body.Prompt = strings.TrimSpace(body.Prompt)
	if body.Prompt == "" || len(body.Prompt) > 4000 {
		WriteJSON(w, 400, map[string]any{"error": "istem boş ya da çok uzun (en çok 4000 karakter)"})
		return
	}
	cfg := s.App.Config()
	var route *config.CustomRoute
	for i := range cfg.Routing.Routes {
		if cfg.Routing.Routes[i].Name == body.Route {
			route = &cfg.Routing.Routes[i]
		}
	}
	if route == nil {
		WriteJSON(w, 404, map[string]any{"error": "yönlendirme bulunamadı"})
		return
	}
	sel, ok := s.pickSelector(cfg, body.Selector)
	if !ok {
		WriteJSON(w, 400, map[string]any{"error": "seçim için kullanılabilir (açık ve anahtarı olan) model yok"})
		return
	}
	already := map[string]bool{}
	if !body.Replace {
		for _, id := range route.Models {
			already[id] = true
		}
	}
	// Aday havuzu: açık sağlayıcıların açık modelleri.
	var pool []core.Model
	provOf := map[string]config.Provider{}
	provNames := map[string]bool{}
	capNames := map[string]bool{}
	for _, m := range cfg.Models {
		p, found := cfg.Provider(m.ProviderID)
		if !m.Enabled || !found || !p.Enabled {
			continue
		}
		if strings.HasSuffix(m.UpstreamID, ":batch") || strings.HasPrefix(m.UpstreamID, "~") {
			continue
		}
		pool = append(pool, m)
		provOf[m.ProviderID] = p
		provNames[p.ID] = true
		for _, c := range m.Capabilities {
			capNames[c] = true
		}
	}
	keys := func(m map[string]bool) string {
		var o []string
		for k := range m {
			o = append(o, k)
		}
		sort.Strings(o)
		return strings.Join(o, ", ")
	}
	ask := func(system, user string, tokens int) (string, error) {
		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()
		return s.App.Registry.Complete(ctx, sel.ProviderID, sel.UpstreamID, system, user, tokens)
	}

	// 1. aşama: tarifi yapısal ölçüte çevir (model listesi gönderilmez; hızlı ve ucuz).
	specSys := "Kullanıcının bir LLM yönlendirme listesi için yazdığı tarifi yapısal ölçüte çeviriyorsun. " +
		"Yanıtın SADECE bir JSON nesnesi olsun, açıklama yok. Alanlar: " +
		"summary (tarifi tek cümlede Türkçe özetle), " +
		"include_kinds (paid=fiyatı olan, free=ücretsiz, subscription=abonelik/yerel; boş=hepsi; 'ücretsiz ve abonelik hariç' ise [\"paid\"]), " +
		"min_price ve max_price (1M token için giriş+çıkış ortalaması USD; yoksa 0), " +
		"providers ve exclude_providers (sağlayıcı kimliği/adı parçaları), speed ([fast,normal,slow]), quality ([en-iyi,dengeli,ekonomik]), " +
		"min_context (token), capabilities, name_any ve name_none (model adında geçen/geçmeyen anahtar sözcükler), " +
		"sort (cheapest|priciest|fastest|best|context|none; 'en ucuz' cheapest, 'en yetenekli/en iyi' best), " +
		"limit (en çok kaç model; sayı yoksa 0), " +
		"subjective (sayıyla süzülemeyen nitelik, örn. 'kod yazmada başarılı'; yoksa boş metin). " +
		"Kullanıcı bir nitelik (kod yazma, Türkçe, akıl yürütme vb.) belirtmişse onu subjective'e yaz; uydurma kısıt ekleme."
	specUser := "Sağlayıcı kimlikleri: " + keys(provNames) + "\nYetenek adları: " + keys(capNames) + "\n\nTarif: " + body.Prompt
	specText, err := ask(specSys, specUser, 1024)
	if err != nil {
		WriteJSON(w, 502, map[string]any{"error": "seçici model yanıt vermedi: " + err.Error(), "selector": sel.ID})
		return
	}
	var spec promptSpec
	if !parseJSONObject(specText, &spec) {
		WriteJSON(w, 502, map[string]any{"error": "seçici modelin yanıtı anlaşılamadı", "selector": sel.ID})
		return
	}

	// Kesin süzme + sıralama (kodla).
	// Var olmayan yetenek adlarını yok say (seçici uydurmuş olabilir).
	var capsOK []string
	for _, c := range spec.Capabilities {
		for k := range capNames {
			if strings.EqualFold(k, c) {
				capsOK = append(capsOK, k)
			}
		}
	}
	spec.Capabilities = capsOK
	filter := func(sp promptSpec) []core.Model {
		var out []core.Model
		for _, m := range pool {
			if !already[m.ID] && sp.match(m, provOf[m.ProviderID]) {
				out = append(out, m)
			}
		}
		return out
	}
	cands := filter(spec)
	relaxed := false
	if len(cands) == 0 && (len(spec.Quality) > 0 || len(spec.Capabilities) > 0 || len(spec.NameAny) > 0) {
		// Çok dar kaldıysa yumuşat: kalite/yetenek/ad ölçütünü bırak, kesin ölçütler (fiyat, tür) kalsın.
		spec.Quality, spec.Capabilities, spec.NameAny = nil, nil, nil
		cands = filter(spec)
		relaxed = true
	}
	sortModels(cands, spec.Sort)
	matched := len(cands)

	limit := spec.Limit
	// 2. aşama: sayıyla ölçülemeyen nitelik varsa kısa listeyi seçici modele sırala.
	if strings.TrimSpace(spec.Subjective) != "" && len(cands) > 1 {
		short := cands
		if spec.Sort == "none" || spec.Sort == "" {
			sortModels(short, "best")
		}
		if len(short) > 150 {
			short = short[:150]
		}
		want := limit
		if want <= 0 || want > len(short) {
			want = len(short)
		}
		var sb strings.Builder
		sb.WriteString("Ölçüt: " + spec.Subjective + "\nEn fazla " + fmt.Sprint(want) + " model seç; en uygun olan en başta. Genel bilginle model adı/ailesine göre değerlendir.\n\nModeller:\n")
		allowed := map[string]core.Model{}
		for _, m := range short {
			allowed[m.ID] = m
			sb.WriteString(modelLine(m) + "\n")
		}
		rankSys := "Yalnız listedeki kimlikleri (ilk sütun) kullan. Yanıtın SADECE bir JSON dizisi olsun, örn: [\"a/b\",\"c/d\"] — en uygundan başlayarak. Uyan yoksa []."
		if text, err := ask(rankSys, sb.String(), 2048); err == nil {
			var ranked []core.Model
			seen := map[string]bool{}
			for _, id := range parseIDArray(text) {
				if m, ok := allowed[id]; ok && !seen[id] {
					seen[id] = true
					ranked = append(ranked, m)
				}
			}
			if len(ranked) > 0 {
				cands = ranked
			}
		}
	}
	if limit > 0 && len(cands) > limit {
		cands = cands[:limit]
	}
	chosen := make([]string, 0, len(cands))
	for _, m := range cands {
		chosen = append(chosen, m.ID)
	}

	// Replace + boş sonuç: mevcut listeyi BOŞALTMA; kullanıcıya haber ver.
	if body.Replace && len(chosen) == 0 {
		WriteJSON(w, 422, map[string]any{"error": "ölçüte uyan model bulunamadı; liste değişmedi",
			"considered": len(pool), "matched": matched, "selector": sel.ID, "summary": spec.Summary, "spec": spec})
		return
	}
	var added []string
	errRouteGone := errors.New("route not found")
	err = s.App.Update(func(c *config.Config) error {
		added = nil
		for i := range c.Routing.Routes {
			rt := &c.Routing.Routes[i]
			if rt.Name != body.Route {
				continue
			}
			// Güncel listeye göre tekilleştir (seçim sırasında liste değişmiş olabilir).
			have := map[string]bool{}
			var next []string
			if !body.Replace {
				for _, id := range rt.Models {
					have[id] = true
				}
				next = append(next, rt.Models...)
			}
			for _, id := range chosen {
				if have[id] {
					continue
				}
				if _, ok := c.Model(id); !ok {
					continue
				}
				have[id] = true
				next = append(next, id)
				added = append(added, id)
			}
			rt.Prompt = body.Prompt
			if next == nil {
				next = []string{}
			}
			rt.Models = next
			return nil
		}
		return errRouteGone
	})
	if errors.Is(err, errRouteGone) {
		WriteJSON(w, 404, map[string]any{"error": "yönlendirme bulunamadı"})
		return
	}
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	if added == nil {
		added = []string{}
	}
	s.App.Store.Audit("admin", "route_prompt_fill", body.Route)
	WriteJSON(w, 200, map[string]any{"added": added, "considered": len(pool), "matched": matched,
		"selector": sel.ID, "summary": spec.Summary, "relaxed": relaxed, "spec": spec})
}
