package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/tekinaltun/llm-router/internal/cli/chart"
)

// resolvePerson, kimlik ya da (büyük/küçük harfe bakmadan) tam ad ile anahtar bulur.
// Aynı ada sahip birden çok anahtar varsa eşleşmeleri listeleyen bir hata döner.
func (r *run) resolvePerson(people []Person, ref string) (Person, error) {
	for _, p := range people {
		if p.ID == ref {
			return p, nil
		}
	}
	var hits []Person
	for _, p := range people {
		if sameName(p.Name, ref) {
			hits = append(hits, p)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return Person{}, &cmdError{msg: r.T("err_key_not_found", ref)}
	}
	var lines []string
	for _, p := range hits {
		lines = append(lines, fmt.Sprintf("  %s  %s", p.ID, p.Name))
	}
	return Person{}, &cmdError{msg: r.T("err_key_ambiguous", ref) + "\n" + strings.Join(lines, "\n")}
}

func (r *run) person(ctx context.Context, c *Client, ref string) (Person, error) {
	people, err := c.People(ctx)
	if err != nil {
		return Person{}, err
	}
	return r.resolvePerson(people, ref)
}

func (r *run) cmdKeys(ctx context.Context) error {
	sub := "list"
	args := r.pos
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "list":
		return r.keysList(ctx)
	case "add":
		if len(args) < 1 {
			return usagef("%s", r.T("usage_keys_add"))
		}
		return r.keysAdd(ctx, strings.Join(args, " "))
	case "pause", "resume":
		if len(args) < 1 {
			return usagef("%s", r.T("usage_keys_ref", sub))
		}
		return r.keysPause(ctx, args[0], sub == "resume")
	case "delete":
		if len(args) < 1 {
			return usagef("%s", r.T("usage_keys_ref", sub))
		}
		return r.keysDelete(ctx, args[0])
	case "show":
		if len(args) < 1 {
			return usagef("%s", r.T("usage_keys_ref", sub))
		}
		return r.keysShow(ctx, args[0])
	case "reset":
		if len(args) < 1 {
			return usagef("%s", r.T("usage_keys_ref", sub))
		}
		return r.keysReset(ctx, args[0])
	case "master":
		return r.keysMaster(ctx)
	}
	return usagef("%s", r.T("err_unknown_sub", "keys", sub))
}

func (r *run) keysList(ctx context.Context) error {
	if r.o.json {
		return r.dump(ctx, apiPrefix+"/people")
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	people, err := c.People(ctx)
	if err != nil {
		return err
	}
	if len(people) == 0 {
		r.println(r.T("keys_none"))
		return nil
	}
	var rows [][]string
	for _, p := range people {
		state := r.style.Green(r.T("state_active"))
		if p.Disabled {
			state = r.style.Yellow(r.T("state_paused"))
		}
		hint := "-"
		if p.KeyPrefix != "" {
			hint = p.KeyPrefix + "…"
		}
		rows = append(rows, []string{p.Name, state, chart.Count(p.Usage.RequestsDay), chart.Count(p.Usage.RequestsMonth),
			chart.Tokens(p.Usage.TokensMonth), hint, r.fmtTime(p.LastUsed), r.style.Dim(p.ID)})
	}
	r.table([]string{r.T("col_name"), r.T("col_state"), r.T("col_req_day"), r.T("col_req_month"),
		r.T("col_tok_month"), r.T("col_key"), r.T("col_last_used"), r.T("col_id")}, rows,
		chart.Left, chart.Left, chart.Right, chart.Right, chart.Right, chart.Left, chart.Left, chart.Left)
	return nil
}

func (r *run) keysAdd(ctx context.Context, name string) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	cp, err := c.CreatePerson(ctx, name)
	if err != nil {
		return err
	}
	if r.o.json {
		return r.printJSON(cp)
	}
	r.println(r.T("key_created", cp.Person.Name))
	r.println(cp.APIKey)
	r.println(r.style.Dim(r.T("key_created_note")))
	return nil
}

func (r *run) keysPause(ctx context.Context, ref string, enable bool) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	p, err := r.person(ctx, c, ref)
	if err != nil {
		return err
	}
	warn, err := c.SetPersonEnabled(ctx, p.ID, enable)
	if err != nil {
		return err
	}
	if r.o.json {
		return r.printJSON(map[string]any{"ok": true, "id": p.ID, "enabled": enable, "warning": warn})
	}
	if enable {
		r.println(r.T("key_resumed", p.Name))
	} else {
		r.println(r.T("key_paused", p.Name))
	}
	if warn != "" {
		r.warnf("%s: %s\n", r.T("warning"), warn)
	}
	return nil
}

func (r *run) keysDelete(ctx context.Context, ref string) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	p, err := r.person(ctx, c, ref)
	if err != nil {
		return err
	}
	if err := r.confirm(r.T("confirm_key_delete", p.Name)); err != nil {
		return err
	}
	warn, err := c.DeletePerson(ctx, p.ID)
	if err != nil {
		return err
	}
	if r.o.json {
		return r.printJSON(map[string]any{"ok": true, "id": p.ID, "warning": warn})
	}
	r.println(r.T("key_deleted", p.Name))
	if warn != "" {
		r.warnf("%s: %s\n", r.T("warning"), warn)
	}
	return nil
}

func (r *run) keysShow(ctx context.Context, ref string) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	p, err := r.person(ctx, c, ref)
	if err != nil {
		return err
	}
	key, err := c.RevealPersonKey(ctx, p.ID)
	if err != nil {
		if ae, ok := err.(*APIError); ok && ae.Status == 404 && Str(ae.Data["error"]) == "key_not_stored" {
			return &cmdError{msg: r.T("err_key_not_stored", p.Name)}
		}
		return err
	}
	if r.o.json {
		return r.printJSON(map[string]any{"id": p.ID, "name": p.Name, "api_key": key})
	}
	r.println(key)
	return nil
}

func (r *run) keysReset(ctx context.Context, ref string) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	p, err := r.person(ctx, c, ref)
	if err != nil {
		return err
	}
	if err := r.confirm(r.T("confirm_key_reset", p.Name)); err != nil {
		return err
	}
	key, err := c.ResetPersonKey(ctx, p.ID)
	if err != nil {
		return err
	}
	if r.o.json {
		return r.printJSON(map[string]any{"id": p.ID, "name": p.Name, "api_key": key})
	}
	r.println(r.T("key_reset", p.Name))
	r.println(key)
	return nil
}

func (r *run) keysMaster(ctx context.Context) error {
	reset := r.fl["reset"] == "true"
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	if reset {
		if err := r.confirm(r.T("confirm_master_reset")); err != nil {
			return err
		}
	}
	key, prefix, err := c.MasterKey(ctx, reset)
	if err != nil {
		return err
	}
	if r.o.json {
		return r.printJSON(map[string]any{"id": "master", "api_key": key, "key_prefix": prefix})
	}
	if reset {
		r.println(r.T("master_reset"))
	}
	r.println(key)
	return nil
}
