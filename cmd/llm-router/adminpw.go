package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/store"
)

// minPasswordLen, yönetim parolasının en az uzunluğu (sunucudaki kuralla aynı).
const minPasswordLen = 6

// resetAdmin, --reset-admin: yönetim parolasını terminalde sorup değiştirir.
// Terminal yoksa LLM_ROUTER_ADMIN_PASSWORD kullanılır; o da yoksa hata döner ve
// eski parola olduğu gibi kalır. Başarıda açık yönetim oturumları kapanır.
func resetAdmin(st *store.Store, in *os.File, out io.Writer) error {
	pw, err := newPassword(in, out)
	if err != nil {
		return err
	}
	hash, err := secure.HashPassword(pw)
	if err != nil {
		return fmt.Errorf("parola özeti: %w", err)
	}
	if err := st.SetAdminHash(hash); err != nil {
		return fmt.Errorf("parola yazılamadı: %w", err)
	}
	st.Audit("cli", "admin_password_reset", "")
	fmt.Fprintln(out, "Yönetim parolası değiştirildi; açık yönetim oturumları kapandı.")
	return nil
}

// newPassword, yeni parolayı alır: terminalde iki kez sorar (3 deneme); terminal
// yoksa ortam değişkenine bakar.
func newPassword(in *os.File, out io.Writer) (string, error) {
	fd := int(in.Fd())
	if !term.IsTerminal(fd) {
		pw := os.Getenv("LLM_ROUTER_ADMIN_PASSWORD")
		switch {
		case pw == "":
			return "", errors.New("yeni parola için terminal gerekli (ya da LLM_ROUTER_ADMIN_PASSWORD verin); parola değişmedi")
		case len([]rune(pw)) < minPasswordLen:
			return "", errors.New("LLM_ROUTER_ADMIN_PASSWORD en az 6 karakter olmalı; parola değişmedi")
		}
		return pw, nil
	}
	ask := func(label string) (string, error) {
		fmt.Fprint(out, label)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(out)
		return strings.TrimRight(string(b), "\r\n"), err
	}
	for try := 0; try < 3; try++ {
		a, err := ask("Yeni yönetim parolası (en az 6 karakter): ")
		if err != nil {
			return "", err
		}
		if len([]rune(a)) < minPasswordLen {
			fmt.Fprintln(out, "Parola en az 6 karakter olmalı.")
			continue
		}
		b, err := ask("Yeni parola (tekrar): ")
		if err != nil {
			return "", err
		}
		if a != b {
			fmt.Fprintln(out, "Parolalar aynı değil.")
			continue
		}
		return a, nil
	}
	return "", errors.New("parola belirlenemedi; parola değişmedi")
}
