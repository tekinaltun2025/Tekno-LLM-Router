//go:build windows

// llm-router-launch: Windows'ta Tekno LLM Router sunucusunu hiçbir pencere
// açmadan (arka planda) başlatır. Pencere alt sistemiyle (-H windowsgui) derlenir,
// bu yüzden çift tıklamada konsol da açılmaz.
//
// Kullanım:
//
//	llm-router-launch.exe               sunucu çalışmıyorsa gizli başlatır, tarayıcıyı açar
//	llm-router-launch.exe --no-browser  yalnız sunucuyu başlatır (metin arayüzü .bat'ları kullanır)
//
// Sunucunun günlüğü (stderr) <klasör>\data\llm-router.log dosyasına yazılır; stdout (ilk parola
// dahil) atılır. İlk parola için "Yonetim parolasini sifirla" kısayolu kullanılır.
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	createNoWindow = 0x08000000
	adminAddr      = "127.0.0.1:8788"
	adminURL       = "http://" + adminAddr
	startTimeout   = 15 * time.Second
	maxLogBytes    = 5 << 20
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
)

func main() {
	noBrowser := flag.Bool("no-browser", false, "yalnız sunucuyu başlat, tarayıcıyı açma")
	flag.Parse()

	exe, err := os.Executable()
	if err != nil {
		fail(msg("Çalışma klasörü bulunamadı.", "Could not find the program folder."), 1)
	}
	dir := filepath.Dir(exe)
	logPath := filepath.Join(dir, "data", "llm-router.log")

	if !reachable() {
		if err := startServer(dir, logPath); err != nil {
			fail(err.Error(), 1)
		}
	}
	if !*noBrowser {
		openBrowser(adminURL)
	}
}

// reachable: yönetim adresi bağlantı kabul ediyor mu?
func reachable() bool {
	c, err := net.DialTimeout("tcp", adminAddr, 500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// startServer: llm-router.exe'yi gizli başlatır ve yönetim adresi açılana kadar bekler.
// Sunucu süre dolmadan kapanırsa (ve adres de hâlâ kapalıysa) hata döner.
func startServer(dir, logPath string) error {
	server := filepath.Join(dir, "llm-router.exe")
	if _, err := os.Stat(server); err != nil {
		return fmt.Errorf(msg("llm-router.exe bulunamadı:\n%s", "llm-router.exe not found:\n%s"), server)
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return err
	}
	if st, err := os.Stat(logPath); err == nil && st.Size() > maxLogBytes {
		_ = os.Truncate(logPath, 0)
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()

	cmd := exec.Command(server)
	cmd.Dir = dir
	// Yalnız stderr (log paketi) günlüğe gider. İlk yönetim parolası stdout'a basılır;
	// stdout atılır, böylece parola düz metin olarak diske yazılmaz.
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()

	deadline := time.After(startTimeout)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if reachable() {
				return nil
			}
		case <-exited:
			if reachable() { // aynı anda başka bir başlatıcı kazandı
				return nil
			}
			return fmt.Errorf(msg(
				"Tekno LLM Router başlatılamadı.\n\nAyrıntı için günlük dosyasına bakın:\n%s",
				"Tekno LLM Router could not start.\n\nSee the log file for details:\n%s"), logPath)
		case <-deadline:
			return nil // süreç yaşıyor, yalnız geç açılıyor; tarayıcı yine de açılır
		}
	}
}

func openBrowser(url string) {
	shell32.NewProc("ShellExecuteW").Call(0,
		uintptr(unsafe.Pointer(utf16("open"))), uintptr(unsafe.Pointer(utf16(url))), 0, 0, 1)
}

func fail(text string, code int) {
	user32.NewProc("MessageBoxW").Call(0,
		uintptr(unsafe.Pointer(utf16(text))), uintptr(unsafe.Pointer(utf16("Tekno LLM Router"))), 0x10)
	os.Exit(code)
}

func utf16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

// msg: Windows dili Türkçeyse tr, değilse en metnini döndürür.
func msg(tr, en string) string {
	var buf [85]uint16
	n, _, _ := kernel32.NewProc("GetUserDefaultLocaleName").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n > 0 && strings.HasPrefix(strings.ToLower(syscall.UTF16ToString(buf[:])), "tr") {
		return tr
	}
	return en
}
