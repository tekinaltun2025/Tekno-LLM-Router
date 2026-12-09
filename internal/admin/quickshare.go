package admin

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/tekinaltun/llm-router/internal/config"
	"github.com/tekinaltun/llm-router/internal/store"
)

// quickShare, ana ekrandan tek tıkla "yerel ağa aç + API anahtarı üret" akışı.
// H2 kuralı gereği önce anahtar oluşturulur, sonra paylaşım açılır.
func (s *Server) quickShare(w http.ResponseWriter, r *http.Request, sc sessionCtx) {
	var req struct {
		Name string `json:"name"`
		// New true ise yeni bir anahtar üretilir; aksi hâlde master anahtar kullanılır.
		New bool `json:"new"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req) // gövde opsiyonel

	iface, ip, cidr, err := pickLANInterface()
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}

	var (
		p       store.Person
		key     string
		created bool // bu çağrıda yeni kişi oluşturuldu mu (hata olursa silinir)
	)
	if req.New {
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = "LAN API"
		}
		p, key, err = s.createPerson(personReq{
			Name:            name,
			Kind:            "app",
			RateLimitPerMin: 60,
			MaxConcurrency:  4,
		})
		created = true
	} else {
		_, hadMaster, _ := s.App.Store.PersonByID(masterKeyID)
		var pfx string
		key, pfx, err = s.ensureMaster(false)
		p = storePerson(masterKeyID, masterKeyName, "app", pfx)
		created = !hadMaster
	}
	if err != nil {
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}

	err = s.App.Update(func(c *config.Config) error {
		c.Sharing.Mode = "network"
		c.Sharing.Interface = iface
		// Otomatik kapanma yok: diğer bilgisayarların bağlantısı kalıcı olsun.
		c.Sharing.AutoOffMinutes = 0
		if len(c.Sharing.AllowedCIDRs) == 0 {
			c.Sharing.AllowedCIDRs = []string{cidr}
		}
		return nil
	})
	if err != nil {
		// Paylaşım açılamadı: üretilen anahtar yetim kalmasın (silinir, kimseye gösterilmez).
		if created {
			_ = s.App.Store.DeletePerson(p.ID)
		}
		WriteJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	s.App.Share.SetOpen(true)
	cfgNow := s.App.Config()
	scheme := "http"
	if cfgNow.Sharing.TLSEnabled {
		scheme = "https"
	}
	s.App.Store.Audit("admin", "quick_share", "person="+p.ID+" iface="+iface)

	WriteJSON(w, 200, map[string]any{
		"ok":        true,
		"api_key":   key,
		"base_url":  fmt.Sprintf("%s://%s:%d/v1", scheme, ip, cfgNow.APIPort),
		"interface": iface,
		"ip":        ip,
		"person":    p.ID,
		"master":    !req.New,
		"note":      "This key is shown once. Store it now.",
	})
}

// pickLANInterface, özel IPv4 adresli, sanal olmayan ilk arayüzü seçer.
func pickLANInterface() (name, ip, cidr string, err error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", "", "", err
	}
	skipPrefixes := []string{"docker", "veth", "br-", "virbr", "tun", "tap", "tailscale", "zt", "wg", "vmnet", "vboxnet", "lo"}
	// Sanal bağdaştırıcılar (VirtualBox/VMware/Hyper-V/WSL, Windows adlarıyla).
	skipContains := []string{"virtualbox", "vmware", "vethernet", "hyper-v", "wsl", "host-only", "loopback", "bluetooth", "pseudo"}
	// Varsayılan yönlü (gerçek internete/yönlendiriciye giden) yerel adres: UDP
	// "bağlantısı" paket göndermez, yalnız işletim sisteminin seçtiği kaynak adresi verir.
	defIP := defaultRouteIPv4()
	bestScore := -1
	for _, in := range ifaces {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 {
			continue
		}
		lower := strings.ToLower(in.Name)
		skip := false
		for _, p := range skipPrefixes {
			if strings.HasPrefix(lower, p) {
				skip = true
				break
			}
		}
		for _, c := range skipContains {
			if strings.Contains(lower, c) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipnet.IP.To4()
			if ip4 == nil || !ip4.IsPrivate() {
				continue
			}
			score := 1
			switch {
			case ip4[0] == 192 && ip4[1] == 168:
				score = 3
			case ip4[0] == 10:
				score = 2
			}
			if ip4[0] == 192 && ip4[1] == 168 && ip4[2] == 56 {
				score = 0 // VirtualBox host-only varsayılan ağı
			}
			if defIP != "" && ip4.String() == defIP {
				score = 10
			}
			if score <= bestScore {
				continue
			}
			ones, _ := ipnet.Mask.Size()
			network := ip4.Mask(ipnet.Mask)
			bestScore = score
			name, ip, cidr = in.Name, ip4.String(), fmt.Sprintf("%s/%d", network.String(), ones)
		}
	}
	if bestScore < 0 {
		return "", "", "", fmt.Errorf("no local network interface found — connect to Wi-Fi or Ethernet, then try again")
	}
	return name, ip, cidr, nil
}

// defaultRouteIPv4, varsayılan yol üzerinden çıkan yerel IPv4 adresini verir
// (bulunamazsa boş). Ağ trafiği oluşturmaz.
func defaultRouteIPv4() string {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok && a.IP.To4() != nil {
		return a.IP.String()
	}
	return ""
}
