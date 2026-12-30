package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

func (r *run) cmdRequests(ctx context.Context) error {
	if len(r.pos) > 0 && r.pos[0] == "show" {
		if len(r.pos) < 2 {
			return usagef("%s", r.T("usage_requests_show"))
		}
		return r.requestShow(ctx, r.pos[1])
	}
	if len(r.pos) > 0 && r.pos[0] != "list" {
		return usagef("%s", r.T("err_unknown_sub", "requests", r.pos[0]))
	}
	limit, err := r.intFlag("limit", 20)
	if err != nil {
		return err
	}
	errsOnly := r.fl["errors"] == "true"
	fetch := limit
	if errsOnly {
		fetch = 1000 // sunucuda durum süzgeci yok; geniş çekip burada süzülür
	}
	if r.o.json && !errsOnly {
		return r.dump(ctx, fmt.Sprintf("%s/requests?limit=%d", apiPrefix, limit))
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	reqs, err := c.Requests(ctx, RequestQuery{Limit: fetch})
	if err != nil {
		return err
	}
	if errsOnly {
		kept := reqs[:0]
		for _, q := range reqs {
			if q.Status != "ok" {
				kept = append(kept, q)
			}
		}
		reqs = kept
	}
	if len(reqs) > limit {
		reqs = reqs[:limit]
	}
	if r.o.json {
		return r.printJSON(map[string]any{"requests": reqs})
	}
	if len(reqs) == 0 {
		r.println(r.T("requests_none"))
		return nil
	}
	var rows [][]string
	for _, q := range reqs {
		rows = append(rows, []string{r.fmtTime(q.TS), nz(q.PersonName), q.Model, q.Task, r.statusCell(q),
			chart.Tokens(q.Usage.Total()), chart.USD(q.Cost.Total), chart.DurationMS(q.DurationMS), r.style.Dim(q.ID)})
	}
	r.table([]string{r.T("col_time"), r.T("col_key"), r.T("col_model"), r.T("col_task"), r.T("col_status"),
		r.T("col_tokens"), r.T("col_cost"), r.T("col_duration"), r.T("col_id")}, rows,
		chart.Left, chart.Left, chart.Left, chart.Left, chart.Left, chart.Right, chart.Right, chart.Right, chart.Left)
	return nil
}

func nz(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func (r *run) statusCell(q RequestRecord) string {
	s := q.Status
	if q.HTTPStatus != 0 && q.Status != "ok" {
		s = fmt.Sprintf("%s %d", q.Status, q.HTTPStatus)
	}
	if q.Status == "ok" {
		return r.style.Green(s)
	}
	return r.style.Red(s)
}

func (r *run) requestShow(ctx context.Context, id string) error {
	if r.o.json {
		return r.dump(ctx, apiPrefix+"/requests/"+url.PathEscape(id))
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	d, err := c.Request(ctx, id)
	if err != nil {
		return err
	}
	q := d.Request
	labels := []string{"lbl_id", "lbl_time", "lbl_key", "lbl_source", "lbl_task", "lbl_rule", "lbl_model", "lbl_status",
		"lbl_tokens", "lbl_cost", "lbl_duration", "lbl_flags"}
	lw := 0
	for _, k := range labels {
		if w := chart.Width(r.T(k)); w > lw {
			lw = w
		}
	}
	row := func(k, v string) { r.kv(r.T(k), lw, v) }
	row("lbl_id", q.ID)
	row("lbl_time", q.TS.Local().Format("2006-01-02 15:04:05"))
	row("lbl_key", nz(q.PersonName))
	row("lbl_source", nz(q.Source)+" · "+nz(q.InboundFormat))
	row("lbl_task", fmt.Sprintf("%s / %s / %s", nz(q.Task), nz(q.Tier), nz(q.Effort)))
	rule := nz(q.Rule)
	if q.Reason != "" {
		rule += " — " + q.Reason
	}
	row("lbl_rule", rule)
	model := q.Provider + "/" + q.Model
	if q.UpstreamModel != "" && q.UpstreamModel != q.Model {
		model += " → " + q.UpstreamModel
	}
	row("lbl_model", model)
	row("lbl_status", r.statusCell(q))
	row("lbl_tokens", fmt.Sprintf("%s in · %s out · %s cache-w · %s cache-r", chart.Tokens(q.Usage.InputTokens),
		chart.Tokens(q.Usage.OutputTokens), chart.Tokens(q.Usage.CacheWriteTokens), chart.Tokens(q.Usage.CacheReadTokens)))
	cost := chart.USD(q.Cost.Total)
	if q.Cost.Estimated {
		cost += " (" + r.T("estimated") + ")"
	}
	row("lbl_cost", cost)
	row("lbl_duration", chart.DurationMS(q.DurationMS))
	var flags []string
	for name, on := range map[string]bool{"stream": q.Stream, "cache-hit": q.CacheHit, "manual": q.Manual} {
		if on {
			flags = append(flags, name)
		}
	}
	if len(flags) > 0 {
		sort.Strings(flags)
		row("lbl_flags", strings.Join(flags, ", "))
	}
	if q.Error != "" {
		r.println()
		r.println(r.style.Red(r.T("lbl_error") + ": " + q.Error))
	}
	if len(d.Attempts) > 0 {
		r.println()
		r.println(r.style.Bold(r.T("attempts")))
		var rows [][]string
		for i, a := range d.Attempts {
			res := r.style.Green("ok")
			if !a.OK {
				res = r.style.Red(nz(a.ErrorClass))
			}
			rows = append(rows, []string{fmt.Sprint(i + 1), a.Provider + "/" + a.Model, res, fmt.Sprint(a.HTTPStatus),
				chart.DurationMS(a.DurationMS), a.Error})
		}
		r.table([]string{"#", r.T("col_model"), r.T("col_status"), "HTTP", r.T("col_duration"), r.T("col_last_error")}, rows,
			chart.Right, chart.Left, chart.Left, chart.Right, chart.Right, chart.Left)
	}
	return nil
}

func (r *run) cmdSettings(ctx context.Context) error {
	sub := "get"
	args := r.pos
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "get":
		if r.o.json {
			return r.dump(ctx, apiPrefix+"/config")
		}
		c, err := r.client(ctx)
		if err != nil {
			return err
		}
		cfg, err := c.Config(ctx)
		if err != nil {
			return err
		}
		rt, sh := Map(cfg["routing"]), Map(cfg["sharing"])
		labels := []string{"lbl_language", "lbl_default_tier", "lbl_ui_mode", "lbl_theme", "lbl_sharing"}
		lw := 0
		for _, k := range labels {
			if w := chart.Width(r.T(k)); w > lw {
				lw = w
			}
		}
		r.kv(r.T(labels[0]), lw, Str(cfg["language"]))
		r.kv(r.T(labels[1]), lw, Str(rt["default_tier"]))
		r.kv(r.T(labels[2]), lw, Str(cfg["ui_mode"]))
		r.kv(r.T(labels[3]), lw, Str(cfg["theme"]))
		r.kv(r.T(labels[4]), lw, Str(sh["mode"]))
		return nil
	case "set":
		if len(args) < 2 {
			return usagef("%s", r.T("usage_settings_set"))
		}
		key, val := args[0], args[1]
		c, err := r.client(ctx)
		if err != nil {
			return err
		}
		switch key {
		case "language":
			if val != "tr" && val != "en" {
				return usagef("%s", r.T("usage_settings_set"))
			}
			err = c.PutSettings(ctx, map[string]any{"language": val})
		case "ui-mode":
			if val != "basic" && val != "advanced" {
				return usagef("%s", r.T("usage_settings_set"))
			}
			err = c.PutSettings(ctx, map[string]any{"ui_mode": val})
		case "default-tier":
			err = c.PutDefaultTier(ctx, val)
		default:
			return usagef("%s", r.T("usage_settings_set"))
		}
		if err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, key: val})
		}
		r.println(r.T("setting_saved", key, val))
		return nil
	}
	return usagef("%s", r.T("err_unknown_sub", "settings", sub))
}

func (r *run) cmdSharing(ctx context.Context) error {
	sub := "status"
	if len(r.pos) > 0 {
		sub = r.pos[0]
	}
	switch sub {
	case "status":
		if r.o.json {
			return r.dump(ctx, apiPrefix+"/sharing")
		}
		c, err := r.client(ctx)
		if err != nil {
			return err
		}
		s, err := c.Sharing(ctx)
		if err != nil {
			return err
		}
		if s.Mode == "" || s.Mode == "off" {
			r.println(r.T("sharing_is_off"))
			return nil
		}
		state := r.T("sharing_closed")
		if s.Open {
			state = r.style.Yellow(r.T("sharing_open"))
		}
		r.println(r.T("sharing_is", s.Mode, state, s.ActivePeople))
		return nil
	case "off":
		c, err := r.client(ctx)
		if err != nil {
			return err
		}
		if err := c.SharingOff(ctx); err != nil {
			return err
		}
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "mode": "off"})
		}
		r.println(r.T("sharing_now_off"))
		return nil
	}
	return usagef("%s", r.T("err_unknown_sub", "sharing", sub))
}

func (r *run) backupImport(ctx context.Context) error {
	if len(r.pos) != 2 {
		return usagef("%s", r.T("usage_backup"))
	}
	data, err := os.ReadFile(r.pos[1])
	if err != nil {
		return &cmdError{msg: err.Error()}
	}
	data, ok := BackupPayload(data)
	if !ok {
		return &cmdError{msg: r.T("err_backup_invalid", r.pos[1])}
	}
	mode := "merge"
	if r.fl["replace"] == "true" {
		mode = "replace"
		if err := r.confirm(r.T("confirm_backup_replace")); err != nil {
			return err
		}
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	res, err := c.ImportBackup(ctx, data, mode)
	if err != nil {
		return err
	}
	if r.o.json {
		return r.printJSON(res)
	}
	for _, w := range res.Warnings {
		r.warnf("%s\n", w)
	}
	r.println(r.T("backup_imported", res.Providers, res.People, res.PeopleSkipped))
	return nil
}

func (r *run) cmdBackup(ctx context.Context) error {
	if len(r.pos) > 0 && r.pos[0] == "import" {
		return r.backupImport(ctx)
	}
	if len(r.pos) == 0 || r.pos[0] != "export" {
		return usagef("%s", r.T("usage_backup"))
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	data, name, err := c.ExportBackup(ctx)
	if err != nil {
		return err
	}
	path := name
	if len(r.pos) > 1 {
		path = r.pos[1]
	}
	if path == "" {
		path = "tekno-llm-router-backup.json"
	}
	r.warnf("%s\n", r.T("backup_warning"))
	if path == "-" {
		_, err := r.out.Write(data)
		return err
	}
	if _, err := os.Stat(path); err == nil && !r.o.yes {
		return &cmdError{msg: r.T("err_file_exists", path)}
	}
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return err
	}
	if r.o.json {
		return r.printJSON(map[string]any{"ok": true, "file": path, "bytes": len(data)})
	}
	r.println(r.T("backup_written", path, len(data)))
	return nil
}

func (r *run) cmdPassword(ctx context.Context) error {
	if !r.env.StdinIsTerminal || r.env.ReadPassword == nil {
		return usagef("%s", r.T("err_no_terminal"))
	}
	ask := func(key string) (string, error) { return r.secret(r.T(key)) }
	// İlk kurulum: parola henüz yok; giriş yapılmaz, mevcut parola sorulmaz, ilk parola belirlenir.
	var err error
	c := r.cl
	first, _ := c.SetupRequired(ctx)
	if !first {
		if c, err = r.client(ctx); err != nil {
			return err
		}
	}
	cur := ""
	if !first {
		if cur, err = ask("prompt_current_password"); err != nil {
			return err
		}
	}
	nw, err := ask("prompt_new_password")
	if err != nil {
		return err
	}
	again, err := ask("prompt_repeat_password")
	if err != nil {
		return err
	}
	if nw != again {
		return &cmdError{msg: r.T("err_password_mismatch")}
	}
	if first {
		err = c.Setup(ctx, nw)
	} else {
		err = c.ChangePassword(ctx, cur, nw)
	}
	if err != nil {
		return err
	}
	if r.o.json {
		return r.printJSON(map[string]any{"ok": true})
	}
	if first {
		r.println(r.T("password_set"))
		return nil
	}
	r.println(r.T("password_changed"))
	return nil
}

func (r *run) cmdLogin(ctx context.Context) error {
	if err := r.auth.Login(ctx, r.cl, true); err != nil {
		return err
	}
	me, err := r.cl.Me(ctx)
	if err != nil {
		return err
	}
	r.me = me
	if r.o.json {
		return r.printJSON(map[string]any{"ok": true, "url": r.base, "method": r.auth.Method, "version": me.Version})
	}
	r.println(r.T("logged_in", r.base, r.auth.Method))
	return nil
}

func (r *run) cmdLogout(ctx context.Context) error {
	cs, ok := r.auth.Cache.Load(r.base)
	if !ok {
		_ = r.auth.Cache.Delete(r.base)
		if r.o.json {
			return r.printJSON(map[string]any{"ok": true, "was_logged_in": false})
		}
		r.println(r.T("not_logged_in"))
		return nil
	}
	r.cl.SetSession(cs.Cookie, cs.CSRF)
	r.cl.Reauth = nil // oturumu kapatmak için yeniden giriş yapılmaz
	lerr := r.cl.Logout(ctx)
	_ = r.auth.Cache.Delete(r.base)
	if lerr != nil {
		if _, ok := lerr.(*ConnError); ok {
			r.warnf("%s\n", r.T("logout_server_unreachable"))
			lerr = nil
		}
		if lerr != nil {
			return lerr
		}
	}
	if r.o.json {
		return r.printJSON(map[string]any{"ok": true, "was_logged_in": true})
	}
	r.println(r.T("logged_out"))
	return nil
}

// cmdAPI, ham yönetim API'si çağrısıdır (gh api benzeri).
func (r *run) cmdAPI(ctx context.Context) error {
	if len(r.pos) < 2 {
		return usagef("%s", r.T("usage_api"))
	}
	method := strings.ToUpper(r.pos[0])
	switch method {
	case "GET", "POST", "PUT", "DELETE", "PATCH":
	default:
		return usagef("%s", r.T("usage_api"))
	}
	path := r.pos[1]
	if !strings.HasPrefix(path, "/admin/") {
		path = apiPrefix + "/" + strings.TrimLeft(path, "/")
	}
	var body []byte
	if d, ok := r.fl["data"]; ok {
		switch {
		case d == "@-":
			b, err := io.ReadAll(io.LimitReader(r.in, 16<<20))
			if err != nil {
				return err
			}
			body = b
		case strings.HasPrefix(d, "@"):
			b, err := os.ReadFile(d[1:])
			if err != nil {
				return err
			}
			body = b
		default:
			body = []byte(d)
		}
		if !json.Valid(body) {
			return usagef("%s", r.T("err_data_not_json"))
		}
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	status, _, data, err := c.DoRaw(ctx, method, path, body)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if json.Indent(&buf, data, "", "  ") != nil {
		buf.Reset()
		buf.Write(data)
	}
	if s := strings.TrimRight(buf.String(), "\n"); s != "" {
		r.println(s)
	}
	if status >= 400 {
		return &cmdError{msg: fmt.Sprintf("HTTP %d", status)}
	}
	return nil
}
