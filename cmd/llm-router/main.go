package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/edition"
	"github.com/tekinaltun/llm-router/internal/runtime"
	"github.com/tekinaltun/llm-router/internal/secure"
	"github.com/tekinaltun/llm-router/internal/state"
	"github.com/tekinaltun/llm-router/internal/store"
)

var Version = "0.1.0-dev"

func main() {
	// Komut verilmişse (örn. `llm-router keys list`) sunucu değil CLI çalışır;
	// komutsuz çağrı eskisi gibi sunucuyu başlatır. "nocli" sürümünde komut
	// yerine tek satırlık bir açıklama basılır (cli_off.go).
	if code, handled := runCommand(os.Args[1:]); handled {
		os.Exit(code)
	}
	log.SetFlags(log.LstdFlags | log.LUTC)
	cfgPath := flag.String("config", "", "config file (default ~/.config/llm-router/config.json)")
	dataDir := flag.String("data", "", "data directory (default ~/.local/share/llm-router)")
	reset := flag.Bool("reset-admin", false, "reset the admin password and print a new one")
	version := flag.Bool("version", false, "print version")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Tekno LLM Router %s (%s)\n\nUsage: llm-router [flags]          start the server\n%s\nServer flags:\n",
			Version, edition.ThisLabel("en"), usageCommandLine)
		flag.PrintDefaults()
	}
	flag.Parse()

	if *version {
		fmt.Println(Version)
		return
	}
	if *cfgPath == "" {
		*cfgPath = defaultConfigPath()
	}
	if *dataDir == "" {
		*dataDir = defaultDataDir()
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		log.Fatalf("data dir: %v", err)
	}
	cfg, created, err := config.Load(*cfgPath, true)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		log.Fatalf("config validation: %v", err)
	}
	if created {
		log.Printf("created config at %s", *cfgPath)
	}
	st, err := store.Open(filepath.Join(*dataDir, "router.db"))
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer st.Close()
	vault, vaultCreated, err := secure.LoadVault(*dataDir)
	if err != nil {
		log.Fatalf("vault: %v", err)
	}
	if vaultCreated {
		log.Printf("created master.key (0600) for provider secret encryption")
	}

	if *reset {
		pw, err := secure.GeneratePassword()
		if err != nil {
			log.Fatalf("password: %v", err)
		}
		hash, err := secure.HashPassword(pw)
		if err != nil {
			log.Fatalf("password hash: %v", err)
		}
		if err := st.SetAdminHash(hash); err != nil {
			log.Fatalf("admin reset: %v", err)
		}
		st.Audit("cli", "admin_password_reset", "")
		printPassword(pw, cfg.AdminPort)
		return
	}

	password, firstRun, err := ensureAdmin(st)
	if err != nil {
		log.Fatalf("admin init: %v", err)
	}
	app := state.New(cfg, *cfgPath, *dataDir, st, vault, Version)
	rt := runtime.New(app)
	if err := rt.Start(); err != nil {
		log.Fatalf("start: %v", err)
	}
	defer rt.Close()
	// Yerel CLI için parolasız giriş jetonu (<veri>/cli.token, 0600); kapanışta silinir.
	// Dinleyiciler açıldıktan SONRA yazılır: aynı veri klasörüyle ikinci kez
	// başlatılıp port çakışmasıyla düşen süreç, çalışan sunucunun jetonunu ezmesin.
	// CLI'siz sürümde (nocli) jeton üretilmez: kullanacak istemci yok.
	defer startLocalToken(app)()

	printBanner(cfg, *cfgPath, *dataDir, firstRun)
	if firstRun && password != "" {
		printPassword(password, cfg.AdminPort)
	}
	if !cfg.Consent.Accepted {
		fmt.Println("  İlk açılış notu: fatura ve sorumluluk size aittir;")
		fmt.Println("  ücret almak yeniden satış sayılabilir; misafir trafiğinde içeriğin")
		if edition.HasUI {
			fmt.Println("  nereye gittiği kullanıcıya bildirilmelidir. Yönetim ekranında onaylayın.")
		} else {
			// CLI sürümünde tarayıcı ekranı yok; onay yönetim API'siyle verilir.
			fmt.Println("  nereye gittiği kullanıcıya bildirilmelidir. Onaylamak için:")
			fmt.Println(`    llm-router api PUT settings --data '{"consent":true}'`)
		}
		fmt.Println()
	}
	if cfg.Sharing.Mode == "internet" && cfg.Sharing.Tunnel.Provider == "tailscale" {
		if host := runtime.TunnelInfo(); host != "" {
			log.Printf("tailscale detected: %s — point Tailscale Serve at 127.0.0.1:%d", host, cfg.Sharing.Tunnel.ListenerPort)
		} else {
			log.Printf("tailscale was not detected; start it before opening internet sharing")
		}
	}

	go maintenance(app)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Printf("shutting down")
}

func ensureAdmin(st *store.Store) (string, bool, error) {
	_, ok, err := st.AdminHash()
	if err != nil {
		return "", false, err
	}
	if ok {
		return "", false, nil
	}
	pw := os.Getenv("LLM_ROUTER_ADMIN_PASSWORD")
	fromEnv := pw != ""
	if fromEnv && len([]rune(pw)) < 12 {
		return "", false, errors.New("LLM_ROUTER_ADMIN_PASSWORD en az 12 karakter olmalı")
	}
	if pw == "" {
		pw, err = secure.GeneratePassword()
		if err != nil {
			return "", false, err
		}
	}
	h, err := secure.HashPassword(pw)
	if err != nil {
		return "", false, err
	}
	if err := st.SetAdminHash(h); err != nil {
		return "", false, err
	}
	st.Audit("system", "admin_initialised", map[bool]string{true: "env", false: "generated"}[fromEnv])
	if fromEnv {
		return "", true, nil
	}
	return pw, true, nil
}

func printPassword(pw string, port int) {
	fmt.Println()
	fmt.Println("============================================================")
	fmt.Println("  YÖNETİM PAROLASI — BİR KEZ GÖSTERİLİR, ŞİMDİ KAYDEDİN")
	// Parola satır başında, tek başına: satırı seçip kopyalayınca boşluk gelmesin.
	fmt.Println()
	fmt.Println(pw)
	fmt.Println()
	if edition.HasUI {
		fmt.Printf("  Yönetim: http://127.0.0.1:%d\n", port)
	} else {
		// CLI sürümünde tarayıcı arayüzü yok; aynı makinede parola da gerekmez.
		fmt.Println("  Yönetim: llm-router tui   (bu makinede parola sormaz)")
		fmt.Printf("  Başka bir adresten bağlanırken (--url http://...:%d) bu parola gerekir.\n", port)
	}
	fmt.Println("  Parola yalnızca argon2id özeti olarak saklanır.")
	fmt.Println("  Kaybederseniz: llm-router --reset-admin")
	fmt.Println("============================================================")
	fmt.Println()
}

func printBanner(cfg *config.Config, cfgPath, dataDir string, firstRun bool) {
	fmt.Println()
	fmt.Println("Tekno LLM Router", Version)
	fmt.Printf("  Edition: %s\n", edition.ThisLabel("en"))
	fmt.Printf("  API    : %s/v1\n", cfg.APIBaseURL())
	if edition.HasUI {
		fmt.Printf("  Admin  : %s\n", cfg.AdminBaseURL())
	} else {
		// Tarayıcı arayüzü yok; adres yalnızca CLI'nin kullandığı yönetim API'sidir.
		fmt.Printf("  Admin  : %s (API only; manage with: llm-router tui)\n", cfg.AdminBaseURL())
	}
	fmt.Printf("  Config : %s\n", cfgPath)
	fmt.Printf("  Data   : %s\n", dataDir)
	fmt.Printf("  Sharing: %s\n", cfg.Sharing.Mode)
	fmt.Println("  Provider keys never leave this machine; logs are metadata-only by default.")
	fmt.Println()
}

func maintenance(app *state.App) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for range t.C {
		maintenanceOnce(app)
	}
}

// maintenanceOnce bir bakım turudur; panik süreci düşürmez, sonraki tur sürer.
func maintenanceOnce(app *state.App) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("maintenance panic: %v", p)
		}
	}()
	{
		cfg := app.Config()
		app.Store.PurgeIdleSessions(time.Duration(cfg.Routing.IdleMinutes) * time.Minute)
		app.Store.PurgeReservations()
		app.Store.PurgeCaches()
		app.Store.PurgeAdminSessions()
		app.Store.PurgeContentLogs()
		app.Limiter.Cleanup()
		cutoff := time.Now().AddDate(0, 0, -cfg.Logging.RetentionDays)
		if n, err := app.Store.PurgeOldRequests(cutoff); err == nil && n > 0 {
			log.Printf("retention: removed %d requests older than %d days", n, cfg.Logging.RetentionDays)
		}
	}
}

func defaultConfigPath() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "llm-router", "config.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "llm-router", "config.json")
}

func defaultDataDir() string {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "llm-router")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "llm-router")
}
