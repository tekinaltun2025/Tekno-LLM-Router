package cli

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/cli/chart"
	"github.com/tekinaltun/llm-router/internal/edition"
)

// healthListMax, status çıktısındaki sağlık listesinin satır sınırıdır (web Genel bakış ile aynı).
const healthListMax = 10

// totalsLine, bir dönemin toplamlarını tek satırda özetler.
func (r *run) totalsLine(t Totals) string {
	parts := []string{
		r.T("n_requests", chart.Count(t.Requests)),
		r.T("n_tokens", chart.Tokens(t.Tokens)),
		chart.USD(t.CostUSD),
	}
	if t.Errors > 0 {
		parts = append(parts, r.style.Red(r.T("n_errors", chart.Count(t.Errors))))
	} else {
		parts = append(parts, r.T("n_errors", "0"))
	}
	if t.Requests > 0 {
		parts = append(parts, r.T("avg_duration", chart.DurationMS(int64(t.AvgMS))))
	}
	return strings.Join(parts, " · ")
}

// kv, hizalı "etiket : değer" satırı yazar.
func (r *run) kv(label string, width int, value string) {
	r.printf("  %s : %s\n", chart.Pad(label, width, chart.Left), value)
}

func (r *run) cmdStatus(ctx context.Context) error {
	if len(r.pos) > 0 {
		switch r.pos[0] {
		case "parked":
			if len(r.pos) > 1 {
				return usagef("%s", r.T("usage_status_parked"))
			}
			return r.statusParked(ctx)
		case "unpark":
			return r.statusUnpark(ctx, r.pos[1:])
		}
		return usagef("%s", r.T("err_unknown_sub", "status", r.pos[0]))
	}
	if r.o.json {
		return r.dump(ctx, apiPrefix+"/overview")
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	o, err := c.Overview(ctx)
	if err != nil {
		return err
	}
	now := r.env.now()
	r.println(r.style.Bold("Tekno LLM Router " + o.Version))
	labels := []string{r.T("lbl_uptime"), r.T("lbl_api"), r.T("lbl_admin"), r.T("lbl_sharing"), r.T("lbl_keys"), r.T("lbl_edition")}
	lw := 0
	for _, l := range labels {
		if w := chart.Width(l); w > lw {
			lw = w
		}
	}
	// Paket satırı: eski sunucu /me'de "edition" göndermez, o zaman satır yok.
	if r.me.Edition != "" {
		r.kv(labels[5], lw, edition.Label(r.me.Edition, r.tr.Lang()))
	}
	if !o.Started.IsZero() {
		r.kv(labels[0], lw, chart.Uptime(now.Sub(o.Started)))
	}
	r.kv(labels[1], lw, o.URLs["local_api"])
	if ca := o.URLs["client_api"]; ca != "" && ca != o.URLs["local_api"] {
		r.printf("  %s   %s\n", strings.Repeat(" ", lw), ca)
	}
	r.kv(labels[2], lw, o.URLs["admin"])
	sh := r.T("sharing_off")
	if o.Sharing.Mode != "" && o.Sharing.Mode != "off" {
		state := r.T("sharing_closed")
		if o.Sharing.Open {
			state = r.style.Yellow(r.T("sharing_open"))
		}
		sh = fmt.Sprintf("%s (%s)", o.Sharing.Mode, state)
	}
	r.kv(labels[3], lw, sh)
	if o.SharingError != "" {
		r.printf("  %s   %s\n", strings.Repeat(" ", lw), r.style.Red(o.SharingError))
	}
	r.kv(labels[4], lw, r.T("keys_summary", o.People, o.PeoplePaused))
	r.println()
	r.printf("%s %s\n", chart.Pad(r.T("lbl_today"), 8, chart.Left), r.totalsLine(o.Today))
	r.printf("%s %s\n", chart.Pad(r.T("lbl_month"), 8, chart.Left), r.totalsLine(o.Month))

	var problems []HealthRow
	for _, h := range o.Health {
		if h.Failures > 0 || h.DisabledUntil.After(now) {
			problems = append(problems, h)
		}
	}
	// yeniden eskiye; updated_at göndermeyen eski sunucuda sıra değişmez
	sort.SliceStable(problems, func(i, j int) bool { return problems[i].UpdatedAt.After(problems[j].UpdatedAt) })
	title := r.T("health_problems")
	if n := len(problems); n > healthListMax {
		problems = problems[:healthListMax]
		title += fmt.Sprintf(" (%d/%d)", healthListMax, n)
	}
	var rows [][]string
	for _, h := range problems {
		until := "-"
		if h.DisabledUntil.After(now) {
			until = chart.Uptime(h.DisabledUntil.Sub(now))
		}
		rows = append(rows, []string{h.ModelID, fmt.Sprint(h.Failures), until, h.LastError})
	}
	r.println()
	if len(rows) == 0 {
		r.println(r.style.Green(r.T("health_ok")))
		return nil
	}
	r.println(r.style.Bold(title))
	r.table([]string{r.T("col_model"), r.T("col_failures"), r.T("col_paused_for"), r.T("col_last_error")}, rows,
		chart.Left, chart.Right, chart.Right, chart.Left)
	return nil
}

// statusParked, sağlayıcı sınırı/hatası yüzünden bekletilen modelleri listeler.
func (r *run) statusParked(ctx context.Context) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	health, err := c.Health(ctx)
	if err != nil {
		return err
	}
	now := r.env.now()
	out := []map[string]any{}
	var rows [][]string
	for _, h := range health {
		if !h.DisabledUntil.After(now) {
			continue
		}
		reason := ParkReason(r.tr, h.LastError)
		out = append(out, map[string]any{"model_id": h.ModelID, "reason": reason, "last_error": h.LastError,
			"until": h.DisabledUntil.Local().Format(time.RFC3339)})
		rows = append(rows, []string{h.ModelID, reason, r.fmtTime(h.DisabledUntil)})
	}
	if r.o.json {
		return r.printJSON(map[string]any{"parked": out})
	}
	if len(rows) == 0 {
		r.println(r.T("parked_none"))
		return nil
	}
	r.table([]string{r.T("col_model"), r.T("col_reason"), r.T("col_until")}, rows, chart.Left, chart.Left, chart.Left)
	return nil
}

// statusUnpark, bir modelin ya da hepsinin bekletmesini kaldırır.
func (r *run) statusUnpark(ctx context.Context, args []string) error {
	if len(args) != 1 || args[0] == "" {
		return usagef("%s", r.T("usage_status_unpark"))
	}
	id := args[0]
	if id == "all" {
		if err := r.confirm(r.T("confirm_unpark_all")); err != nil {
			return err
		}
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	msg := r.T("unparked_all")
	if id == "all" {
		err = c.ClearAllHealth(ctx)
	} else {
		var health []HealthRow
		if health, err = c.Health(ctx); err != nil {
			return err
		}
		found := false
		for _, h := range health {
			found = found || h.ModelID == id
		}
		msg = r.T("unparked", id)
		if found {
			err = c.ClearHealth(ctx, id)
		} else {
			// sunucu bilinmeyen kimliğe de "tamam" der; burada ayırt edilir
			models, merr := c.Models(ctx)
			if merr != nil {
				return merr
			}
			known := false
			for _, m := range models {
				known = known || m.ID() == id
			}
			if !known {
				return &cmdError{msg: r.T("err_model_unknown", id)}
			}
			msg = r.T("not_parked", id)
		}
	}
	if err != nil {
		return err
	}
	if r.o.json {
		return r.printJSON(map[string]any{"ok": true, "model": id})
	}
	r.println(msg)
	return nil
}

// metricOf, --metric değerine göre bir noktadan sayıyı alır.
func metricOf(metric string) (func(DayPoint) float64, func(StatRow) float64, error) {
	switch metric {
	case "", "requests":
		return func(p DayPoint) float64 { return float64(p.Requests) }, func(s StatRow) float64 { return float64(s.Requests) }, nil
	case "tokens":
		return func(p DayPoint) float64 { return float64(p.Tokens) }, func(s StatRow) float64 { return float64(s.Tokens) }, nil
	case "errors":
		return func(p DayPoint) float64 { return float64(p.Errors) }, func(s StatRow) float64 { return float64(s.Errors) }, nil
	}
	return nil, nil, usagef("--metric must be requests, tokens or errors")
}

func (r *run) cmdUsage(ctx context.Context) error {
	days, err := r.intFlag("days", 30)
	if err != nil {
		return err
	}
	if days > 30 {
		return usagef("--days must be 1..30 (the server keeps a 30-day daily series)")
	}
	metric := r.fl["metric"]
	dayVal, statVal, err := metricOf(metric)
	if err != nil {
		return err
	}
	if metric == "" {
		metric = "requests"
	}
	if r.o.json {
		return r.dump(ctx, apiPrefix+"/overview")
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	o, err := c.Overview(ctx)
	if err != nil {
		return err
	}
	mname := r.T("metric_" + metric)

	series := o.DailySeries
	if len(series) > days {
		series = series[len(series)-days:]
	}
	vals := make([]float64, len(series))
	labels := make([]string, len(series))
	var total, peak float64
	for i, p := range series {
		vals[i] = dayVal(p)
		total += vals[i]
		if vals[i] > peak {
			peak = vals[i]
		}
		labels[i] = p.Day
		if len(p.Day) >= 10 {
			labels[i] = p.Day[5:]
		}
	}
	r.println(r.style.Bold(r.T("usage_daily", mname, len(series))) +
		r.style.Dim("  "+r.T("usage_total_peak", chart.Compact(total), chart.Compact(peak))))
	r.chart(vals, labels)

	mvals := make([]float64, len(o.MonthlySeries))
	mlabels := make([]string, len(o.MonthlySeries))
	for i, p := range o.MonthlySeries {
		mvals[i], mlabels[i] = dayVal(p), p.Day
	}
	r.println()
	r.println(r.style.Bold(r.T("usage_monthly", mname, len(o.MonthlySeries))))
	r.chart(mvals, mlabels)

	r.rank(r.T("top_models"), o.ModelsMonth, statVal)
	r.rank(r.T("top_providers"), o.ProvidersMonth, statVal)
	r.rank(r.T("top_keys"), o.PersonsMonth, statVal)
	return nil
}

func (r *run) chart(vals []float64, labels []string) {
	lines := chart.BarChart(chart.BarChartOptions{Values: vals, Labels: labels, Height: 8, Width: r.width(), Style: r.style})
	if len(lines) == 0 {
		r.println(r.style.Dim(r.T("no_data")))
		return
	}
	for _, l := range lines {
		r.println(l)
	}
}

// rank, ilk 8 satırı yatay çubuklarla yazar (değere göre azalan).
func (r *run) rank(title string, rows []StatRow, val func(StatRow) float64) {
	sorted := append([]StatRow(nil), rows...)
	sort.SliceStable(sorted, func(i, j int) bool { return val(sorted[i]) > val(sorted[j]) })
	if len(sorted) > 8 {
		sorted = sorted[:8]
	}
	r.println()
	r.println(r.style.Bold(title))
	var items []chart.HBarItem
	for _, s := range sorted {
		key := s.Key
		if key == "" {
			key = "-"
		}
		items = append(items, chart.HBarItem{Label: key, Value: val(s),
			Text: fmt.Sprintf("%s · %s", chart.Compact(val(s)), chart.USD(s.CostUSD))})
	}
	lines := chart.HBars(items, r.width(), r.style)
	if len(lines) == 0 {
		r.println(r.style.Dim(r.T("no_data")))
		return
	}
	for _, l := range lines {
		r.println(l)
	}
}

// fmtTime, kayıt zamanını yerel saatte kısa yazar (bugünse yalnız saat).
func (r *run) fmtTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	lt := t.Local()
	now := r.env.now().Local()
	if lt.Year() == now.Year() && lt.YearDay() == now.YearDay() {
		return lt.Format("15:04:05")
	}
	return lt.Format("01-02 15:04")
}
