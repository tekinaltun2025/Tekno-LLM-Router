package cli

import (
	"context"
	"io"
	"os"
)

// TUIParams, tam ekran arayüzünün (internal/tui) ihtiyaç duyduğu her şeydir.
// Arayüz paketi cli'yi içe aktarır; ters yön olmasın diye başlatma işlevi
// Env.TUI üzerinden dışarıdan (cmd/llm-router) verilir.
type TUIParams struct {
	Client *Client // oturum açmış istemci (Reauth sessiz çalışır, parola istemi kapalı)
	Me     Me      // bağlanırken alınan /me yanıtı

	BaseURL     string // yönetim adresi
	ConfigPath  string
	DataDir     string
	LoginMethod string // cache|token|env|prompt
	Lang        string // başlangıç dili (tr|en)
	LangFixed   bool   // --lang verildi: sunucu dili ezmez
	Version     string

	Getenv func(string) string
	Stdin  io.Reader
	Stdout io.Writer
}

// WriteFileAtomic, dosyayı geçici dosya + yeniden adlandırma ile yazar (arayüzün
// yedek dışa aktarması da kullanır).
func WriteFileAtomic(path string, data []byte, mode os.FileMode) error {
	return writeFileAtomic(path, data, mode)
}

// cmdTUI, `llm-router tui` komutudur.
func (r *run) cmdTUI(ctx context.Context) error {
	if r.env.TUI == nil {
		r.println(r.T("tui_unavailable"))
		return &cmdError{msg: r.T("tui_unavailable_short")}
	}
	if !r.env.StdoutIsTerminal || !r.env.StdinIsTerminal {
		return usagef("%s", r.T("err_tui_needs_terminal"))
	}
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	// Arayüz terminali ele geçirdikten sonra parola istemi çıkamaz: oturum düşerse
	// yeniden giriş yalnız jeton dosyası / ortam değişkeniyle denenir.
	r.auth.PromptPassword = nil
	lang := r.tr.Lang()
	return r.env.TUI(ctx, TUIParams{
		Client: c, Me: r.me, BaseURL: r.base, ConfigPath: r.cfgPath, DataDir: r.dataDir,
		LoginMethod: r.auth.Method, Lang: lang, LangFixed: r.langFixed, Version: r.env.Version,
		Getenv: r.env.getenv, Stdin: r.env.Stdin, Stdout: r.env.Stdout,
	})
}
