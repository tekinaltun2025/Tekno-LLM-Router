package cli

import (
	"context"
	"fmt"
	"sort"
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
	case "test", "enable", "disable", "set-key", "delete-key", "discover":
	default:
		return usagef("%s", r.T("err_unknown_sub", "providers", sub))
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
		total[m.ProviderID()]++
		if m.Enabled() {
			on[m.ProviderID()]++
		}
	}
	var rows [][]string
	for _, p := range provs {
		state := r.style.Dim(r.T("state_off"))
		if p.Enabled() {
			state = r.style.Green(r.T("state_on"))
		}
		rows = append(rows, []string{p.ID(), p.Name(), state, r.keyCell(p), fmt.Sprintf("%d/%d", on[p.ID()], total[p.ID()])})
	}
	r.table([]string{r.T("col_id"), r.T("col_name"), r.T("col_enabled"), r.T("col_key"), r.T("col_models")}, rows,
		chart.Left, chart.Left, chart.Left, chart.Left, chart.Right)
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
	prov, all := r.fl["provider"], r.fl["all"] == "true"
	var rows [][]string
	hidden := 0
	for _, m := range models {
		if prov != "" && !sameName(m.ProviderID(), prov) {
			continue
		}
		if !all && !m.Enabled() {
			hidden++
			continue
		}
		state := r.style.Green(r.T("state_on"))
		switch {
		case m.AutoDisabled():
			state = r.style.Yellow(r.T("state_auto_off"))
		case !m.Enabled():
			state = r.style.Dim(r.T("state_off"))
		}
		rows = append(rows, []string{m.ID(), m.ProviderID(), m.Quality(), chart.Compact(Num(m["context_window"])), state})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i][0] < rows[j][0] })
	r.table([]string{r.T("col_id"), r.T("col_provider"), r.T("col_quality"), r.T("col_context"), r.T("col_state")}, rows,
		chart.Left, chart.Left, chart.Left, chart.Right, chart.Left)
	if hidden > 0 {
		r.println(r.style.Dim(r.T("models_hidden", hidden)))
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
		name := strings.Join(args, " ")
		for _, rt := range info.Routes {
			if !sameName(rt.Name, name) {
				continue
			}
			r.println(r.style.Bold(rt.Name))
			r.println(r.T("route_mode", routeMode(rt.Mode)))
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
		return &cmdError{msg: r.T("err_route_not_found", name)}
	}
	r.println(r.T("default_tier_is", info.DefaultTier))
	r.println()
	if len(info.Routes) == 0 {
		r.println(r.T("routes_none"))
		return nil
	}
	var rows [][]string
	for _, rt := range info.Routes {
		rows = append(rows, []string{rt.Name, routeMode(rt.Mode), fmt.Sprint(len(rt.Models))})
	}
	r.table([]string{r.T("col_name"), r.T("col_mode"), r.T("col_models")}, rows, chart.Left, chart.Left, chart.Right)
	return nil
}

// routeMode: boş mod sunucuda "fallback" (sırayla dene) anlamına gelir.
func routeMode(m string) string {
	if m == "" {
		return "fallback"
	}
	return m
}
