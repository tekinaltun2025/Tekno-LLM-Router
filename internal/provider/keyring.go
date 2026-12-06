package provider

import (
	"os/exec"
	"strings"
)

// keyringPut stores a provider key in the OS keyring when a supported helper is
// installed. The encrypted local vault remains the fallback.
func keyringPut(providerID, secret string) bool {
	if p, err := exec.LookPath("secret-tool"); err == nil {
		cmd := exec.Command(p, "store", "--label=llm-router provider key", "service", "llm-router-provider", "provider", providerID)
		cmd.Stdin = strings.NewReader(secret)
		return cmd.Run() == nil
	}
	if p, err := exec.LookPath("security"); err == nil { // macOS
		cmd := exec.Command(p, macKeychainPutArgs(providerID, secret)...)
		return cmd.Run() == nil
	}
	return false
}

func keyringGet(providerID string) (string, bool) {
	if p, err := exec.LookPath("secret-tool"); err == nil {
		out, err := exec.Command(p, "lookup", "service", "llm-router-provider", "provider", providerID).Output()
		return string(out), err == nil && len(out) > 0
	}
	if p, err := exec.LookPath("security"); err == nil {
		out, err := exec.Command(p, macKeychainGetArgs(providerID)...).Output()
		return strings.TrimSpace(string(out)), err == nil && len(out) > 0
	}
	return "", false
}

func keyringDelete(providerID string) {
	if p, err := exec.LookPath("secret-tool"); err == nil {
		_ = exec.Command(p, "clear", "service", "llm-router-provider", "provider", providerID).Run()
	}
	if p, err := exec.LookPath("security"); err == nil {
		_ = exec.Command(p, macKeychainDeleteArgs(providerID)...).Run()
	}
}

// macOS anahtarlık kaydı hesap (-a) + servis (-s) ile tanımlanır; hesap olarak
// sağlayıcı kimliği kullanılır, böylece her sağlayıcının kendi kaydı olur.
const macKeychainService = "llm-router-provider"

func macKeychainPutArgs(providerID, secret string) []string {
	return []string{"add-generic-password", "-U", "-a", providerID, "-s", macKeychainService, "-l", providerID, "-w", secret}
}

func macKeychainGetArgs(providerID string) []string {
	return []string{"find-generic-password", "-a", providerID, "-s", macKeychainService, "-w"}
}

func macKeychainDeleteArgs(providerID string) []string {
	return []string{"delete-generic-password", "-a", providerID, "-s", macKeychainService}
}
