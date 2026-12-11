package cli

import (
	"strings"

	"github.com/tekinaltun/llm-router/internal/edition"
)

// help, genel ya da komuta özgü yardımı yazar (ağa dokunmaz).
func (r *run) help(topic string) error {
	if topic != "" {
		if txt := r.T("help_" + topic); txt != "help_"+topic {
			r.println(txt)
			return nil
		}
		return usagef("%s", r.T("err_unknown_command", topic))
	}
	// Başlık satırına bu ikilinin paketi eklenir (ağa dokunmaz).
	head, rest, _ := strings.Cut(r.T("help_main"), "\n")
	r.println(head + " · " + r.T("help_edition", edition.ThisLabel(r.tr.Lang())))
	if rest != "" {
		r.println(rest)
	}
	return nil
}
