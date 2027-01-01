package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

func (r *run) cmdProviders(ctx context.Context) error {
	sub := "list"
	args := r.pos
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	if sub == "list" {
		return r.providersList(ctx)
	}
	switch sub {
	case "test", "enable", "disable", "set-key", "delete-key", "discover", "subscription", "billing", "session-header", "auto-add":
	default:
		return usagef("%s", r.T("err_unknown_sub", "providers", sub))
	}
	if sub == "subscription" && (len(args) != 2 || (args[1] != "on" && args[1] != "off")) {
		return usagef("%s", r.T("usage_providers_sub"))
	}
	if sub == "auto-add" && (len(args) != 2 || (args[1] != "on" && args[1] != "off")) {
		return usagef("%s", r.T("usage_providers_autoadd"))
	}
	var billing, header string
	switch sub {
	case "billing":
		if len(args) != 2 {
			return usagef("%s", r.T("usage_providers_billing"))
		}
		switch args[1] {
		case "auto":
		case "free", "subscription", "credit":
			billing = args[1]
		default:
			return usagef("%s", r.T("usage_providers_billing"))
		}
	case "session-header":
		if len(args) != 2 || args[1] == "" {
			return usagef("%s", r.T("usage_providers_header"))
		}
		if args[1] != "none" {
			header = args[1]
		}
	}
	if len(args) < 1 {
		return usagef("%s", r.T("usage_providers_id", sub))
	}
	id := args[0]
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	switch sub {
	case "test":
		res, err := c.TestProvider(ctx, id, "", false)
		if err != nil {
			return err
		}
		if r.o.json {
			if err := r.printJSON(res); err != nil {
				return err
			}
		} else if res.OK {
			msg := r.T("provider_test_ok", id, res.LatencyMS)
			if res.ModelsAdded > 0 {
				msg += " · " + r.T("provider_models_added", res.ModelsAdded)
			}
			r.println(r.style.Green(msg))
		}
		if !res.OK {
			// Hata tek kez, çıkış koduyla birlikte stderr'e yazılır (fail).
			return &cmdError{msg: r.T("provider_test_fail", id) + ": " + res.Error}
		}
		return nil
	case "enable", "disable":
		on := sub == "enable"
		if err := c.SetProviderEnabled(ctx, id, on); err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": id, "enabled": on})
		}
		if on {
			r.println(r.T("provider_enabled", id))
		} else {
			r.println(r.T("provider_disabled", id))
		}
		return nil
	case "subscription":
		on := args[1] == "on"
		if !on { // Claude Code köprüsü her zaman ücretli abonelik sayılır
			views, err := c.Providers(ctx)
			if err != nil {
				return err
			}
			for _, v := range views {
				if v.ID() == id && v.Kind() == "claudecode" {
					return &cmdError{msg: r.T("tui_sub_bridge")}
				}
			}
		}
		if err := c.SetProviderSubscription(ctx, id, on); err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": id, "subscription": on})
		}
		if on {
			r.println(r.T("provider_subscription_on", id))
		} else {
			r.println(r.T("provider_subscription_off", id))
		}
		return nil
	case "billing":
		if err := c.SetProviderBilling(ctx, id, billing); err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": id, "billing": billing})
		}
		r.println(r.T("provider_billing_set", id, args[1]))
		return nil
	case "auto-add":
		on := args[1] == "on"
		if err := c.SetProviderAutoAdd(ctx, id, on); err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": id, "auto_add": on})
		}
		r.println(r.T("provider_autoadd_set", id, args[1]))
		return nil
	case "session-header":
		if err := c.SetProviderSessionHeader(ctx, id, header); err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": id, "session_header": header})
		}
		if header == "" {
			r.println(r.T("provider_header_cleared", id))
		} else {
			r.println(r.T("provider_header_set", id, header))
		}
		return nil
	case "set-key":
		// Anahtar ASLA argümandan alınmaz (kabuk geçmişine ve süreç listesine düşer).
		if len(args) > 1 {
			return usagef("%s", r.T("err_key_not_argv"))
		}
		key, err := r.secret(r.T("prompt_provider_key", id))
		if err != nil {
			return err
		}
		if key == "" {
			return &cmdError{msg: r.T("err_key_empty")}
		}
		hint, err := c.SetProviderKey(ctx, id, key)
		if err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": id, "key_hint": hint})
		}
		r.println(r.T("provider_key_saved", id, hint))
		return nil
	case "delete-key":
		if err := r.confirm(r.T("confirm_provider_key_delete", id)); err != nil {
			return err
		}
		if err := c.DeleteProviderKey(ctx, id); err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": id})
		}
		r.println(r.T("provider_key_deleted", id))
		return nil
	case "discover":
		res, err := c.DiscoverProvider(ctx, id)
		if err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(res)
		}
		r.println(r.T("provider_discovered", id, res.Total, res.Added, res.Skipped))
		return nil
	}
	return nil
}

func (r *run) providersList(ctx context.Context) error {
	if r.o.json {
		return r.dump(ctx, apiPrefix+"/providers")
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	provs, err := c.Providers(ctx)
	if err != nil {
		return err
	}
	models, err := c.Models(ctx)
	if err != nil {
		return err
	}
	on, total := map[string]int{}, map[string]int{}
	for _, m := range models {
		if m.Hidden() {
			continue
		}
		total[m.ProviderID()]++
		if m.Enabled() {
			on[m.ProviderID()]++
		}
	}
	hasHeader := false
	for _, p := range provs {
		hasHeader = hasHeader || p.SessionHeader() != ""
	}
	var rows [][]string
	for _, p := range provs {
		state := r.style.Dim(r.T("state_off"))
		if p.Enabled() {
			state = r.style.Green(r.T("state_on"))
		}
		plan := p.Plan(r.tr)
		if plan == "" {
			plan = r.style.Dim("-")
		}
		if p.NoAutoAdd() {
			plan += " · " + r.T("no_auto_add")
		}
		row := []string{p.ID(), p.Name(), state, r.keyCell(p), fmt.Sprintf("%d/%d", on[p.ID()], total[p.ID()]), plan}
		if hasHeader {
			row = append(row, nz(p.SessionHeader()))
		}
		rows = append(rows, row)
	}
	head := []string{r.T("col_id"), r.T("col_name"), r.T("col_enabled"), r.T("col_key"), r.T("col_models"), r.T("col_plan")}
	aligns := []chart.Align{chart.Left, chart.Left, chart.Left, chart.Left, chart.Right, chart.Left}
	if hasHeader {
		head, aligns = append(head, r.T("col_session_header")), append(aligns, chart.Left)
	}
	r.table(head, rows, aligns...)
	return nil
}

// keyCell, sağlayıcının anahtar durumunu tek hücrede özetler.
func (r *run) keyCell(p ProviderView) string {
	switch {
	case p.AuthNone() && !(p.KeyOptional() && p.KeyPresent):
		return r.style.Dim("-")
	case !p.KeyPresent:
		return r.style.Yellow(r.T("key_missing"))
	case strings.HasPrefix(p.KeySource, "env:"):
		return p.KeySource
	case p.KeyHint != "":
		return p.KeyLabel(r.tr) + " " + p.KeyHint
	}
	return p.KeyLabel(r.tr)
}

func (r *run) cmdModels(ctx context.Context) error {
	sub := "list"
	args := r.pos
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "list":
		return r.modelsList(ctx)
	case "add":
		if len(args) < 2 {
			return usagef("%s", r.T("usage_models_add"))
		}
		c, err := r.client(ctx)
		if err != nil {
			return err
		}
		m, err := c.AddModel(ctx, args[0], args[1], r.fl["name"])
		if err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "model": m})
		}
		r.println(r.T("model_added", m.ID()))
		return nil
	case "hide", "unhide", "remove":
		if len(args) < 1 {
			return usagef("%s", r.T("usage_models_id", sub))
		}
		c, err := r.client(ctx)
		if err != nil {
			return err
		}
		id := args[0]
		var routes []string
		switch sub {
		case "hide":
			routes, err = c.HideModel(ctx, id)
		case "unhide":
			routes, err = c.UnhideModel(ctx, id)
		default:
			if err := r.confirm(r.T("confirm_model_remove", id)); err != nil {
				return err
			}
			routes, err = c.RemoveModel(ctx, id)
		}
		if err != nil {
			return err
		}
		if routes == nil {
			routes = []string{}
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": id, "routes": routes})
		}
		r.println(r.T("model_"+sub+"_done", id, len(routes)))
		return nil
	case "context":
		if len(args) < 2 {
			return usagef("%s", r.T("usage_models_context"))
		}
		n, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil || n < 0 {
			return usagef("%s", r.T("usage_models_context"))
		}
		c, err := r.client(ctx)
		if err != nil {
			return err
		}
		if err := c.SetModelContext(ctx, args[0], n); err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": args[0], "context_window": n})
		}
		r.println(r.T("model_context_done", args[0], n))
		return nil
	case "free", "unfree":
		if len(args) < 1 {
			return usagef("%s", r.T("usage_models_id", sub))
		}
		c, err := r.client(ctx)
		if err != nil {
			return err
		}
		if err := c.SetModelFree(ctx, args[0], sub == "free"); err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": args[0], "free": sub == "free"})
		}
		r.println(r.T("model_"+sub+"_done", args[0]))
		return nil
	case "enable", "disable":
		if len(args) < 1 {
			return usagef("%s", r.T("usage_models_id", sub))
		}
		c, err := r.client(ctx)
		if err != nil {
			return err
		}
		on := sub == "enable"
		if err := c.SetModelEnabled(ctx, args[0], on); err != nil {
			if errors.Is(err, ErrModelHidden) {
				return &cmdError{msg: r.T("err_model_hidden", args[0], args[0])}
			}
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "id": args[0], "enabled": on})
		}
		if on {
			r.println(r.T("model_enabled", args[0]))
		} else {
			r.println(r.T("model_disabled", args[0]))
		}
		return nil
	}
	return usagef("%s", r.T("err_unknown_sub", "models", sub))
}

func (r *run) modelsList(ctx context.Context) error {
	if r.o.json {
		return r.dump(ctx, apiPrefix+"/models")
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	models, err := c.Models(ctx)
	if err != nil {
		return err
	}
	prov, all, onlyHidden := r.fl["provider"], r.fl["all"] == "true", r.fl["hidden"] == "true"
	var rows [][]string
	hidden, gizli := 0, 0
	for _, m := range models {
		if prov != "" && !sameName(m.ProviderID(), prov) {
			continue
		}
		if onlyHidden && !m.Hidden() {
			continue
		}
		if !onlyHidden && !all && m.Hidden() {
			gizli++
			continue
		}
		if !onlyHidden && !all && !m.Enabled() {
			hidden++
			continue
		}
		state := r.style.Green(r.T("state_on"))
		switch {
		case m.Hidden():
			state = r.style.Dim(r.T("state_hidden"))
		case m.AutoDisabled():
			state = r.style.Yellow(r.T("state_auto_off"))
		case !m.Enabled():
			state = r.style.Dim(r.T("state_off"))
		}
		if m.Free() {
			state += " " + r.style.Green(r.T("state_free_mark"))
		}
		window := r.T("context_unknown")
		if n := Num(m["context_window"]); n > 0 {
			window = chart.Compact(n)
		}
		rows = append(rows, []string{m.ID(), m.ProviderID(), m.Quality(), window, state})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i][0] < rows[j][0] })
	r.table([]string{r.T("col_id"), r.T("col_provider"), r.T("col_quality"), r.T("col_context"), r.T("col_state")}, rows,
		chart.Left, chart.Left, chart.Left, chart.Right, chart.Left)
	if hidden > 0 {
		r.println(r.style.Dim(r.T("models_hidden", hidden)))
	}
	if gizli > 0 {
		r.println(r.style.Dim(r.T("models_gizli", gizli)))
	}
	return nil
}

func (r *run) cmdRoutes(ctx context.Context) error {
	sub := "list"
	args := r.pos
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "list", "show":
	case "mode", "fallback", "background", "free-only":
		return r.routesEdit(ctx, sub, args)
	default:
		return usagef("%s", r.T("err_unknown_sub", "routes", sub))
	}
	if sub == "show" && len(args) < 1 {
		return usagef("%s", r.T("usage_routes_show"))
	}
	if r.o.json {
		return r.dump(ctx, apiPrefix+"/routing")
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	info, err := c.Routing(ctx)
	if err != nil {
		return err
	}
	if sub == "show" {
		names := make([]string, len(info.Routes))
		for i, rt := range info.Routes {
			names[i] = rt.Name
		}
		i, err := r.findRoute(names, strings.Join(args, " "))
		if err != nil {
			return err
		}
		rt := info.Routes[i]
		r.println(r.style.Bold(rt.Name))
		r.println(r.T("route_mode", routeMode(rt.Mode)))
		if rt.FreeOnly {
			r.println(r.T("route_free_only", "on"))
		}
		if rt.Prompt != "" {
			r.println(r.T("route_prompt", rt.Prompt))
		}
		for i, m := range rt.Models {
			r.printf("%3d. %s\n", i+1, m)
		}
		if len(rt.Models) == 0 {
			r.println(r.style.Dim(r.T("route_empty")))
		}
		return nil
	}
	r.println(r.T("default_tier_is", info.DefaultTier))
	r.println(r.T("route_explicit_is", nz(Str(info.Routing["explicit_fallback_route"]))))
	r.println(r.T("route_background_is", nz(Str(info.Routing["background_route"]))))
	r.println()
	if len(info.Routes) == 0 {
		r.println(r.T("routes_none"))
		return nil
	}
	var rows [][]string
	for _, rt := range info.Routes {
		mode := routeMode(rt.Mode)
		if rt.FreeOnly {
			mode += ", " + r.T("free_only")
		}
		rows = append(rows, []string{rt.Name, mode, fmt.Sprint(len(rt.Models))})
	}
	r.table([]string{r.T("col_name"), r.T("col_mode"), r.T("col_models")}, rows, chart.Left, chart.Left, chart.Right)
	return nil
}

// foldRoute, Türkçe İ/I/ı harflerini de "i" sayan büyük/küçük harf katlamasıdır.
var foldRoute = strings.NewReplacer("İ", "i", "I", "i", "ı", "i")

// findRoute, kullanıcının yazdığı yönlendirme adının dizinini verir: önce tam
// eşleşme, yoksa katlanmış eşleşme; birden çok aday varsa hata.
func (r *run) findRoute(names []string, typed string) (int, error) {
	if i := slices.Index(names, typed); i >= 0 {
		return i, nil
	}
	fold := func(s string) string { return strings.ToLower(foldRoute.Replace(s)) }
	var hits []int
	var found []string
	for i, n := range names {
		if fold(n) == fold(typed) {
			hits, found = append(hits, i), append(found, n)
		}
	}
	switch len(hits) {
	case 0:
		return 0, &cmdError{msg: r.T("err_route_not_found", typed)}
	case 1:
		return hits[0], nil
	}
	return 0, &cmdError{msg: r.T("err_route_ambiguous", typed, strings.Join(found, ", "))}
}

// routesEdit, yönlendirme modunu ya da yedek/arka plan yönlendirmesini değiştirir.
// Yönlendirme nesnesi ham okunup bütünüyle geri yazılır: diğer alanlar korunur.
func (r *run) routesEdit(ctx context.Context, sub string, args []string) error {
	var name, mode string
	clearRef := false
	switch {
	case sub == "mode":
		if len(args) < 2 {
			return usagef("%s", r.T("usage_routes_mode"))
		}
		// yönlendirme adı boşluk içerebilir: son argüman moddur
		name, mode = strings.Join(args[:len(args)-1], " "), args[len(args)-1]
		switch mode {
		case "fallback", "round_robin", "random", "balanced":
		default:
			return usagef("%s", r.T("usage_routes_mode"))
		}
	case sub == "free-only":
		if len(args) < 2 || (args[len(args)-1] != "on" && args[len(args)-1] != "off") {
			return usagef("%s", r.T("usage_routes_freeonly"))
		}
		name, mode = strings.Join(args[:len(args)-1], " "), args[len(args)-1]
	case r.fl["clear"] == "true":
		if len(args) > 0 {
			return usagef("%s", r.T("usage_routes_ref", sub))
		}
		clearRef = true
	case len(args) < 1:
		return usagef("%s", r.T("usage_routes_ref", sub))
	default:
		name = strings.Join(args, " ")
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	info, err := c.Routing(ctx)
	if err != nil {
		return err
	}
	var target map[string]any
	list, _ := info.Routing["routes"].([]any)
	names := make([]string, len(list))
	for i, x := range list {
		names[i] = Str(Map(x)["name"])
	}
	switch {
	case clearRef:
	case (sub == "fallback" || sub == "background") && name == "none":
		// "none" temizleme sözcüğüdür; aynı adda yönlendirme varsa niyet belirsizdir
		if slices.Contains(names, "none") {
			return usagef("%s", r.T("err_route_none_ambiguous", sub))
		}
		name = ""
	default:
		i, err := r.findRoute(names, name)
		if err != nil {
			return err
		}
		// sunucuya kayıtlı ad yazılır
		target, name = Map(list[i]), names[i]
	}
	key := ""
	switch sub {
	case "mode":
		target["mode"] = mode
	case "free-only":
		if mode == "on" {
			target["free_only"] = true
		} else {
			delete(target, "free_only")
		}
	case "fallback":
		key = "explicit_fallback_route"
	default:
		key = "background_route"
	}
	if key != "" {
		if name == "" {
			delete(info.Routing, key)
		} else {
			info.Routing[key] = name
		}
	}
	if err := c.PutRouting(ctx, info.Routing); err != nil {
		return err
	}
	if r.o.json {
		out := map[string]any{"ok": true}
		if sub == "free-only" {
			out["name"], out["free_only"] = name, mode == "on"
		} else if key == "" {
			out["name"], out["mode"] = name, mode
		} else {
			out[key] = name
		}
		return r.printJSON(out)
	}
	switch sub {
	case "mode":
		r.println(r.T("route_mode_set", name, mode))
	case "free-only":
		r.println(r.T("route_free_only_set", name, mode))
	case "fallback":
		r.println(r.T("route_explicit_is", nz(name)))
	default:
		r.println(r.T("route_background_is", nz(name)))
	}
	return nil
}

// routeMode: boş mod sunucuda "fallback" (sırayla dene) anlamına gelir.
func routeMode(m string) string {
	if m == "" {
		return "fallback"
	}
	return m
}
