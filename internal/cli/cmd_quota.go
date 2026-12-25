package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/cli/chart"
	"github.com/tekinaltun/llm-router/internal/quota"
)

// ErrNoQuota: sunucu eski; /quotas yanıtında "auto"/"providers" yok.
var ErrNoQuota = errors.New("the server does not report quotas")

// QuotaReport, GET /admin/api/quotas yanıtının otomatik kota bölümüdür.
type QuotaReport struct {
	Auto      QuotaAuto
	Providers []ProviderQuota

	rawAuto, rawProviders json.RawMessage // --json: sunucunun gönderdiği gibi
}

// QuotaAuto, otomatik denetimin ayarı ve son çalışmasıdır.
type QuotaAuto struct {
	IntervalMinutes int    `json:"interval_minutes"`
	LastRun         string `json:"last_run"` // RFC3339 ya da boş
}

// ProviderQuota, bir sağlayıcının kota durumudur.
type ProviderQuota struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Billing     string                 `json:"billing"`
	Status      string                 `json:"status"`
	Note        string                 `json:"note"`
	Source      string                 `json:"source"` // api | measured
	FetchedAt   string                 `json:"fetched_at"`
	States      map[string]quota.State `json:"states"`
	Windows     []quota.Window         `json:"windows"`
	FreeModels  *int                   `json:"free_models"` // nil = bilinmiyor
	RequestsDay int64                  `json:"requests_day"`
	TokensDay   int64                  `json:"tokens_day"`
}

// Quotas, kota raporunu çeker; refresh true ise sunucu önce sağlayıcıları sorgular.
func (c *Client) Quotas(ctx context.Context, refresh bool) (QuotaReport, error) {
	path := apiPrefix + "/quotas"
	if refresh {
		path += "?refresh=1"
	}
	var raw map[string]json.RawMessage
	var rep QuotaReport
	if err := c.Do(ctx, "GET", path, nil, &raw); err != nil {
		if noQuotaRoute(err) {
			err = ErrNoQuota
		}
		return rep, err
	}
	rep.rawAuto, rep.rawProviders = raw["auto"], raw["providers"]
	if rep.rawAuto == nil || rep.rawProviders == nil {
		return rep, ErrNoQuota
	}
	if err := json.Unmarshal(rep.rawAuto, &rep.Auto); err != nil {
		return rep, fmt.Errorf("unexpected response from %s: %w", path, err)
	}
	if err := json.Unmarshal(rep.rawProviders, &rep.Providers); err != nil {
		return rep, fmt.Errorf("unexpected response from %s: %w", path, err)
	}
	return rep, nil
}

// noQuotaRoute, sunucuda bu yolun hiç olmadığını söyler (404/405).
func noQuotaRoute(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && (ae.Status == 404 || ae.Status == 405)
}

// SetQuotaInterval, otomatik denetim aralığını yazar (dakika; 0 = kapalı).
func (c *Client) SetQuotaInterval(ctx context.Context, minutes int) error {
	var out struct {
		OK bool `json:"ok"`
	}
	err := c.Do(ctx, "PUT", apiPrefix+"/quotas/settings", map[string]any{"interval_minutes": minutes}, &out)
	if noQuotaRoute(err) || err == nil && !out.OK {
		return ErrNoQuota
	}
	return err
}

// --- biçimleme (tam ekran arayüz de kullanır) ---------------------------------

// quotaWord, "quota_<grup>_<ad>" anahtarının metnidir; bilinmeyen ad aynen döner.
func quotaWord(tr Translator, group, name string) string {
	key := "quota_" + group + "_" + name
	if s := tr.T(key); s != key {
		return s
	}
	return name
}

// QuotaStates, bilinen sınıf durumlarını "ücretsiz uygun · kredi bitti" biçiminde verir.
// Sunucu yalnız sağlayıcıda olan sınıfları gönderir. Hiçbiri bilinmiyorsa sorgu
// sonucunu (giriş, hata, sorgulanacak...) yazar; hiç sınıf yoksa "-".
func QuotaStates(tr Translator, p ProviderQuota) string {
	paidEmpty := p.States[quota.ScopeSubscription] == quota.Empty && p.States[quota.ScopeCredit] == quota.Empty
	var parts []string
	classes := false
	for _, class := range []string{quota.ScopeFree, quota.ScopeSubscription, quota.ScopeCredit} {
		s, ok := p.States[class]
		classes = classes || ok
		switch {
		case paidEmpty && class == quota.ScopeSubscription:
			parts = append(parts, tr.T("quota_paid_empty"))
		case paidEmpty && class == quota.ScopeCredit, s == "", s == quota.Unknown:
		default:
			parts = append(parts, quotaWord(tr, "scope", class)+" "+quotaWord(tr, "state", string(s)))
		}
	}
	switch {
	case len(parts) > 0:
		return strings.Join(parts, " · ")
	case p.Status != "" && p.Status != quota.StatusOK:
		return quotaWord(tr, "status", p.Status)
	case classes:
		return quotaWord(tr, "state", string(quota.Unknown))
	}
	return "-"
}

// QuotaWorst, sağlayıcının en kötü sınıf durumudur (renklendirme için).
func QuotaWorst(p ProviderQuota) quota.State {
	worst := quota.Unknown
	rank := map[quota.State]int{quota.OK: 1, quota.Low: 2, quota.Empty: 3}
	for _, s := range p.States {
		if rank[s] > rank[worst] {
			worst = s
		}
	}
	return worst
}

// QuotaNote, sunucunun notunu tek satır yapar; yalnız ölçülen sağlayıcıda bugünkü kullanımı ekler.
func QuotaNote(tr Translator, p ProviderQuota) string {
	var parts []string
	if n := strings.Join(strings.Fields(chart.StripANSI(p.Note)), " "); n != "" {
		parts = append(parts, n)
	}
	if p.Source == "measured" {
		parts = append(parts, tr.T("quota_measured", chart.Count(p.RequestsDay), chart.Tokens(p.TokensDay)))
	}
	return strings.Join(parts, " · ")
}

// QuotaFree, ücretsiz model sayısıdır (bilinmiyorsa "-", sıfır değil).
func QuotaFree(p ProviderQuota) string {
	if p.FreeModels == nil {
		return "-"
	}
	return strconv.Itoa(*p.FreeModels)
}

func quotaAmount(tr Translator, v float64, unit string) string {
	if v < 0 && unit != "percent" { // eksi işareti para simgesinden önce: -$0.42
		return "-" + quotaAmount(tr, -v, unit)
	}
	switch unit {
	case "usd":
		return chart.USD(v)
	case "cny":
		return fmt.Sprintf("¥%.2f", v)
	case "percent":
		return fmt.Sprintf("%.0f%%", v)
	}
	return chart.Compact(v)
}

// quotaUnit, para ve yüzde dışındaki birimlerin adını sona ekler.
func quotaUnit(tr Translator, unit string) string {
	switch unit {
	case "", "usd", "cny", "percent":
		return ""
	}
	return " " + quotaWord(tr, "unit", unit)
}

// QuotaWindowCells, bir pencerenin ad, sınıf, kalan ve kullanılan sütunlarıdır.
// Bilinmeyen sayılar "-" kalır.
func QuotaWindowCells(tr Translator, w quota.Window) (name, scope, left, used string) {
	name, scope = quotaWord(tr, "win", w.Key), quotaWord(tr, "scope", w.Scope)
	if w.Info {
		scope += " (" + tr.T("quota_info") + ")"
	}
	left, used = "-", "-"
	if w.Remaining != nil {
		left = quotaAmount(tr, *w.Remaining, w.Unit)
		if w.Limit != nil {
			left += " / " + quotaAmount(tr, *w.Limit, w.Unit)
		}
		left += quotaUnit(tr, w.Unit)
	}
	switch {
	case w.UsedPercent != nil:
		used = fmt.Sprintf("%.0f%%", *w.UsedPercent)
	case w.Used != nil:
		used = quotaAmount(tr, *w.Used, w.Unit)
		if w.Remaining == nil { // birim kalan sütununda yazılıysa yinelenmez (80 sütun)
			used += quotaUnit(tr, w.Unit)
		}
	}
	return name, scope, left, used
}

// QuotaTime, RFC3339 metnini ayrıştırır (boş ya da geçersizse sıfır zaman).
func QuotaTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	if t.Year() < 2000 {
		return time.Time{}
	}
	return t
}

// --- komut ----------------------------------------------------------------------

func (r *run) cmdQuota(ctx context.Context) error {
	sub := ""
	if len(r.pos) > 0 {
		sub = r.pos[0]
	}
	switch sub {
	case "", "list":
		if len(r.pos) > 1 {
			return usagef("%s", r.T("usage_quota"))
		}
		return r.quotaList(ctx)
	case "interval":
		return r.quotaInterval(ctx)
	}
	return usagef("%s", r.T("err_unknown_sub", "quota", sub))
}

func (r *run) quotaErr(err error) error {
	if errors.Is(err, ErrNoQuota) {
		return &cmdError{msg: r.T("quota_unsupported_server")}
	}
	return err
}

func (r *run) quotaInterval(ctx context.Context) error {
	if len(r.pos) != 2 {
		return usagef("%s", r.T("usage_quota_interval"))
	}
	n, err := strconv.Atoi(r.pos[1])
	if err != nil || n != 0 && (n < 5 || n > 1440) {
		return usagef("%s", r.T("usage_quota_interval"))
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	if err := c.SetQuotaInterval(ctx, n); err != nil {
		return r.quotaErr(err)
	}
	if r.o.json {
		return r.printJSON(map[string]any{"ok": true, "interval_minutes": n})
	}
	r.println(QuotaIntervalText(r.tr, n))
	return nil
}

// QuotaIntervalText, otomatik denetim ayarını cümle olarak verir.
func QuotaIntervalText(tr Translator, minutes int) string {
	if minutes <= 0 {
		return tr.T("quota_auto_off")
	}
	return tr.T("quota_auto_every", minutes)
}

func (r *run) quotaColor(s quota.State, text string) string {
	switch s {
	case quota.Empty:
		return r.style.Red(text)
	case quota.Low:
		return r.style.Yellow(text)
	case quota.OK:
		return r.style.Green(text)
	}
	return text
}

func (r *run) quotaList(ctx context.Context) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	rep, err := c.Quotas(ctx, r.fl["refresh"] == "true")
	if err != nil {
		return r.quotaErr(err)
	}
	if r.o.json {
		return r.printJSON(map[string]json.RawMessage{"auto": rep.rawAuto, "providers": rep.rawProviders})
	}
	head := QuotaIntervalText(r.tr, rep.Auto.IntervalMinutes)
	if t := QuotaTime(rep.Auto.LastRun); !t.IsZero() {
		head += " · " + r.T("quota_last_run", r.fmtTime(t))
	}
	r.println(head)
	if len(rep.Providers) == 0 {
		r.println(r.T("quota_none"))
		return nil
	}
	providers := append([]ProviderQuota(nil), rep.Providers...)
	sort.SliceStable(providers, func(i, j int) bool {
		return strings.ToLower(providers[i].Name) < strings.ToLower(providers[j].Name)
	})
	// İki tablo (80 sütuna sığsın): sağlayıcı özeti, sonra pencereler; en altta notlar.
	var sum, win [][]string
	var notes []string
	anyEmpty := false
	for _, p := range providers {
		name := p.Name
		if name == "" {
			name = p.ID
		}
		checked := "-"
		if t := QuotaTime(p.FetchedAt); !t.IsZero() {
			checked = r.fmtTime(t)
		}
		anyEmpty = anyEmpty || QuotaWorst(p) == quota.Empty
		sum = append(sum, []string{name, r.quotaColor(QuotaWorst(p), QuotaStates(r.tr, p)), QuotaFree(p), checked})
		if note := QuotaNote(r.tr, p); note != "" {
			notes = append(notes, name+": "+note)
		}
		for i, w := range p.Windows {
			if i > 0 {
				name = "" // sağlayıcı adı yalnız ilk pencere satırında
			}
			wn, scope, left, used := QuotaWindowCells(r.tr, w)
			reset := "-"
			if w.ResetsAt != nil {
				reset = r.fmtTime(*w.ResetsAt)
			}
			win = append(win, []string{name, wn, scope, left, used, reset})
		}
	}
	r.println()
	r.table([]string{r.T("col_provider"), r.T("col_state"), r.T("col_free_models"), r.T("col_checked")}, sum,
		chart.Left, chart.Left, chart.Right, chart.Left)
	if len(win) > 0 {
		r.println()
		r.table([]string{r.T("col_provider"), r.T("col_window"), r.T("col_class"), r.T("col_left"), r.T("col_used"), r.T("col_resets")}, win,
			chart.Left, chart.Left, chart.Left, chart.Right, chart.Right, chart.Left)
	}
	if anyEmpty {
		r.println()
		r.println(r.T("quota_moved"))
	}
	if len(notes) > 0 {
		r.println()
		for _, n := range notes {
			r.println(n)
		}
	}
	return nil
}
