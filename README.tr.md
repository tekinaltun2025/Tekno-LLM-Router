# Tekno LLM Router

**English:** [README.md](README.md)

Tek makinede çalışan, uygulamalarınızın bağlandığı tek bir API ucu ve tarayıcıda açılan tek bir yönetim ekranı. Her isteği görev türüne ve kalite kademesine göre açık kurallarla yönlendirir, oturum boyunca modeli sabitler ve sağlayıcı/kişi başı istek-token limitlerini istek gitmeden denetler.

Ekranda para bütçesi veya maliyet hesabı gösterilmez; yalnız kullanım ve kalan limitler görünür.

## Ekran görüntüleri

Temiz bir demo örneğinden alınmış gerçek ekran görüntüleri (kişisel veri yok).

### Genel bakış — bağlantı bilgileri, tek tıkla API anahtarı, kullanım kartları
![Genel bakış](docs/screenshots/genel-bakis.png)

### Sağlayıcılar — model kontrolü, yenileme zamanlaması, kompakt kartlar
![Sağlayıcılar](docs/screenshots/saglayicilar.png)

### İstemcilerin `/v1/models` listesinde gördüğü

Sıra seçim kolaylığı için şöyle:

1. **Önce senin yönlendirme grupların** (`code`, `chat`, `auto`, `fast`, `best`…) — `owned_by: tekno-route`.
2. Klasik kısayollar (`auto/ekonomik`, `auto/dengeli`, `auto/en-iyi`).
3. **Tüm sağlayıcıların etkin modelleri**, `sağlayıcı/model` biçiminde (ör. `anthropic/claude-sonnet-5-5`); sağlayıcı adı `owned_by` alanında.

Gemini istemcileri aynı sırayı `GET /v1beta/models` üzerinden alır.

## Yönlendirme — kendi grupların, yetenek ve ücret etiketli model ağacı
![Yönlendirme](docs/screenshots/yonlendirme.png)

### Limitler — sağlayıcı başına istek/token limitleri
![Limitler](docs/screenshots/limitler.png)

### Ayarlar — özellikler ve tam yapılandırma dışa/içe aktarma
![Ayarlar](docs/screenshots/ayarlar.png)

### Mobil görünüm
<img src="docs/screenshots/mobil.png" width="320" alt="Mobil görünüm">

## Durum

| Aşama | Kapsam | Durum |
|---|---|---|
| 1a | A–G'nin [1] maddeleri, H2/H3/H9 | Tamamlandı ve testli |
| 1b | H'nin kalan [1] maddeleri | Tamamlandı ve testli (davet, kişi anahtarı, Host/Origin, geçici yasak, paylaşımı kesme) |
| 2a | A–G'nin [2] maddeleri | Büyük ölçüde tamam; aşağıdaki eksikler var |
| 2b | H15–H18, I1–I9 | Bağlantı uygulaması, eşleştirme, imzalı istek, pinleme, durum çalışıyor; Tailscale/Cloudflare kurulumu sizin tarafınızda |
| 2c | J1–J9 | Tarama, güven sınıflaması, onaylı ekleme, kota takibi çalışıyor; J10 yeniden doğrulama yok |
| 3 | Kalan [3] maddeleri | Kısmen; aşağıda açıkça listelendi |

Eksikler yapılmış gibi gösterilmez: [Eksikler](#eksikler-ve-sınırlar) bölümüne bakın.

## Kurulum

Gereken: Go 1.27 veya daha yenisi. SQLite sürücüsü cgo gerektirmez.

```bash
cd llm-router
go mod verify
go build -trimpath -o llm-router ./cmd/llm-router
go build -trimpath -o llm-router-connect ./cmd/llm-router-connect
```

Windows ve macOS için çapraz derleme:

```bash
make cross
# dist/llm-router-linux-amd64, dist/llm-router-windows-amd64.exe, dist/llm-router-darwin-arm64 ...
```

Hazır kurulum paketleri:

```bash
./scripts/package.sh 0.1.0
# dist/llm-router-0.1.0-linux-amd64.tar.gz
# dist/llm-router-0.1.0-darwin-arm64.tar.gz
# dist/llm-router-0.1.0-windows-amd64.zip
# dist/llm-router-0.1.0-all-platforms.zip + SHA256SUMS.txt
```

Paketlerin içinde `install.sh` / `install.ps1`, README, güvenlik notları ve systemd kullanıcı birimi vardır. Binaries imzasızdır; macOS Gatekeeper ve Windows SmartScreen uyarabilir (aşağıdaki notlara bakın).

Bağımlılıklar `go.mod` içinde sabittir ve `go.sum` ile özetlenir. Kendiliğinden güncelleme, telemetri ve dışarıya haber verme yoktur.

## İlk açılış

```bash
./llm-router
```

Varsayılan yollar:

- Yapılandırma: `~/.config/llm-router/config.json` (0600)
- Veri: `~/.local/share/llm-router/` (`router.db`, `master.key` 0600)
- API: `http://127.0.0.1:8787/v1`
- Yönetim: `http://127.0.0.1:8788`

İlk açılışta yönetim parolası **bir kez** üretilir ve terminale yazılır; yalnız argon2id özeti saklanır. Kaybederseniz:

```bash
./llm-router --reset-admin
```

Ortam değişkenleriyle farklı yol ve parola (yalnız ilk kurulumda):

```bash
LLM_ROUTER_ADMIN_PASSWORD='...' ./llm-router --config /path/config.json --data /path/data
```

İlk girişte fatura/sorumluluk, yeniden satış ve misafir bilgilendirmesi onayı istenir. Yönetim ekranı her zaman yalnız `127.0.0.1` üzerinde ve ayrı porttadır; paylaşım yalnız API'yi açar.

## Sağlayıcılar

Yönetim → **Sağlayıcılar**:

1. Karttaki **Ortam değişkeni** alanına anahtarın bulunduğu değişkeni yazın (önerilen), veya **API anahtarı** alanına anahtarı girip **Anahtarı kaydet**'e basın.
2. Anahtar işletim sistemi anahtarlığında (`secret-tool` / macOS `security`) varsa orada, yoksa `master.key` ile şifrelenmiş yerel kasada tutulur.
3. **Bağlantıyı test et** ile doğrulayın. Özel sağlayıcı adresi ancak başarılı testten sonra etkinleştirilebilir.
4. Anahtarlar hiçbir uçtan geri döndürülmez; ekranda yalnız son dört karakter veya ortam değişkeni adı görünür.

Hazır kartlar: Anthropic, OpenAI, Google Gemini, Alibaba DashScope (International), OpenRouter, LM Studio (yerel), Claude Code köprüsü (abonelikle yerel kullanım; bkz. `docs/CLAUDE-CODE.md`). Ayrıca OpenAI veya Anthropic uyumlu özel adres eklenebilir.

Model kimlikleri, bağlam pencereleri ve sağlayıcı kaynakları katalogda satır bazında **kaynak bağlantısı + doğrulama tarihi** ile durur. Fiyat alanları arka plan kataloğunda tutulabilir; yönetim ekranında para hesabı gösterilmez. Kaynaklar: `docs/PRICES.md`.

## İstemci bağlantısı

Önce **Paylaşım → Kişi / uygulama ekle** ile bir anahtar oluşturun. Anahtar bir kez gösterilir; kaydedin.

### OpenAI uyumlu istemciler (OpenCode, Cline, Continue, kendi betikleriniz)

- Base URL: `http://127.0.0.1:8787/v1`
- API key: oluşturduğunuz kişi anahtarı
- Model: `auto`, `auto/ekonomik`, `auto/dengeli`, `auto/en-iyi` veya katalogdaki somut bir model kimliği

OpenCode örneği (`opencode.json`):

```json
{
  "$schema": "https://opencode.ai/config.json",
  "provider": {
    "llmrouter": {
      "npm": "@ai-sdk/openai-compatible",
      "options": { "baseURL": "http://127.0.0.1:8787/v1", "apiKey": "llmr_..." },
      "models": { "auto": { "name": "LLM Router auto" } }
    }
  },
  "model": "llmrouter/auto"
}
```

Cline/Continue: sağlayıcı olarak "OpenAI Compatible" seçin, base URL ve anahtarı girin, model alanına `auto` yazın.

### Claude Code (Anthropic Messages)

```bash
export ANTHROPIC_BASE_URL=http://127.0.0.1:8787
export ANTHROPIC_API_KEY=llmr_...
export ANTHROPIC_MODEL=auto
claude
```

Claude Code bazen model adını doğrulamak isteyebilir; bu durumda `auto` yerine katalogdaki `claude-sonnet-5-5` gibi bir kimlik verin. Yönlendirici bu isteği elle seçim sayar ve **başka modele çevirmez**; sağlayıcı Anthropic değilse yalnız biçim çevirisi yapar.

### Kendi uygulamanız / curl

```bash
curl http://127.0.0.1:8787/v1/chat/completions \
  -H 'Authorization: Bearer llmr_...' \
  -H 'Content-Type: application/json' \
  -H 'X-LLM-Session-Id: benim-oturumum' \
  -H 'X-LLM-Task: deep' \
  -H 'X-LLM-Tier: dengeli' \
  -d '{"model":"auto","messages":[{"role":"user","content":"Merhaba"}]}'
```

Yanıt başlıkları: `X-LLM-Request-Id`, `X-LLM-Provider`, `X-LLM-Model`, `X-LLM-Model-ID`, `X-LLM-Task`, `X-LLM-Tier`, `X-LLM-Effort`, `X-LLM-Rule`, `X-LLM-Reason`, `X-LLM-Attempts`, `X-LLM-Cache`, `X-LLM-Warning-B64`.

## Yönlendirme

Model adı `auto*` ise karar oturum başında verilir ve oturum boyunca sabitlenir (varsayılan 45 dakika boşta kalınca düşer). Sıra:

1. Açık model isteği (elle seçim; asla ezilmez)
2. Çağıranın `X-LLM-Task` etiketi
3. Yetenek gereksinimi (görsel, araç, düşünme, bağlam)
4. Token sayısı (>100k → uzun bağlam)
5. Anahtar kelime
6. Varsayılan

Ardından sert elemeler (izin/yasak, yetenek, bağlama sığma, hassas → yerel, limit durumu, sağlık) ve **kalite eşiğini geçen sağlıklı aday** seçilir. Kalan adaylar yedek zinciridir. Yedek yalnız hata, zaman aşımı, 429 veya ret üzerine denenir; her deneme kayıtta ayrı görünür.

Görev türleri: `default`, `background`, `deep`, `long_context`, `web_search`. Kademeler: `ekonomik`, `dengeli`, `en-iyi`. Tablo 5×3'tür; her hücrede model, effort ve yedek sırası vardır. Kolay adımda effort düşer, model değişmez.

## Limitler

Ekranda para bütçesi yoktur. Yönetim → **Limitler**:

- Sağlayıcı başına RPM, RPD, TPM, TPD, aylık token kotası ve eşzamanlılık.
- Kişi/uygulama başına günlük/aylık istek ve token limiti.
- Sağlayıcı yanıtlarındaki `anthropic-ratelimit-*` ve `x-ratelimit-*` başlıkları okunur; kalan istek/token ve sıfırlanma zamanı gösterilir.
- Limit dolunca yedek zincirdeki sıradaki sağlayıcıya geçilir; kişi limiti dolunca 429 + `Retry-After`.
- Limit denetimi istek gitmeden yapılır ve eşzamanlı isteklerde korunur.

Claude Pro/Max abonelik kotası resmî API'de yayınlanmaz. Bu ekran yalnız API anahtarının döndürdüğü rate-limit başlıklarını ve sizin elle girdiğiniz limitleri gösterir; abonelik planı limitlerini okuyamaz.

## Paylaşım

Üç konum: **Kapalı / Yerel ağ / İnternet**. Varsayılan kapalı.

- En az bir etkin kişi anahtarı yoksa paylaşım açılamaz (H2).
- Yerel ağda ağ arayüzü ve/veya CIDR izin listesi gerekir; Host ve Origin her istekte denetlenir (127.0.0.1 dahil).
- İnternet modu port açmaz. Program yalnız `127.0.0.1:<tunnel_port>` üzerinde bir tünel dinleyicisi açar; Tailscale Serve / Cloudflare Tunnel bu adrese yönlendirilir. `Tailscale-User-Login`, `Cf-Access-Authenticated-User-Email` veya `X-Tunnel-Identity` başlığı ikinci katman olarak doğrulanabilir.
- Paylaşım kapatılınca açık akışlar kesilir; otomatik kapanma süresi vardır.
- Davet tek kullanımlıdır, kısa ömürlüdür ve anahtar taşımaz. Onayı siz verirsiniz; cihaz anahtarını bir kez alır.
- Yerel ağda TLS açılabilir; davet, sertifikanın SPKI SHA-256 parmak izini taşır.

## Bağlantı uygulaması (`llm-router-connect`)

```bash
# 1) Yönetim ekranında kişi oluşturun, davet üretin
# 2) Cihazda:
llm-router-connect pair --server http://192.168.1.10:8787 --invite <davet> --name laptop
# 3) Yerel köprü:
llm-router-connect serve
# 4) İstemci ayarı:
llm-router-connect key
```

- Köprü yalnız `127.0.0.1:8790` üzerinde dinler; istemciler yerel adresi görür.
- Köprü, yerel token ile kişi anahtarını değiştirir; tarayıcı `Origin` başlığı taşıyan istekleri reddeder.
- Cihaz Ed25519 anahtarı üretir; özel anahtar cihazdan çıkmaz. Her istek imzalanır; sunucu nonce tekrarını reddeder. Çalınan kişi anahtarı imza olmadan çalışmaz.
- Sunucu sertifikası SPKI ile pinlenir. HTTPS yoksa program uyarır.
- Otomatik güncelleme yoktur; `status` güncellemenin elle yapıldığını söyler.

## Ücretsiz kaynaklar

Yönetim → **Ücretsiz kaynaklar** ekranında ne hazır sağlayıcı listesi ne de model/sağlayıcı soran bir kutu vardır. Tek bir **Ara** düğmesi basılır; program internette kalıcı ve geçici ücretsiz LLM sağlayıcılarını/modellerini tarar (Hacker News ve GitHub arama sonuçları + resmî ücretsiz katman dizini). Arama yalnız düğmeye basınca çalışır; hiçbir API anahtarı, istem veya yerel dosya dışarı gönderilmez. Sayfa metni talimat olarak çalıştırılmaz.

Resmî sağlayıcı sonuçları seçilip eklenebilir. Topluluk/liste/gateway sonuçları yalnız kaynak olarak gösterilir ve sağlayıcı kartına dönüştürülemez; böylece ters vekil veya paylaşılan anahtar siteleri yanlışlıkla eklenmez.

Sonuç kartlarını işaretleyip **Seçilenleri ekle**'ye basın. Seçilenler **kapalı** sağlayıcı kartı olarak eklenir; anahtarı siz girer, bağlantı testini geçmeden trafik alamaz. Yalnız sağlayıcının kendi resmî ücretsiz katmanı "eklenebilir"dir; ters vekiller, paylaşılan anahtarlar ve web arayüzü taklitleri "eklenemez" olarak işaretlenir.

Eklenen ücretsiz sağlayıcı varsayılan olarak yalnız Ekonomik kademede, hassas olmayan işlerde ve misafir trafiğine kapalıdır. Dakika/gün kotası dolunca yedek zincirdeki sıradaki hedefe geçilir.

## Güvenlik özeti

- Varsayılan tüm dinleyiciler `127.0.0.1`; yönetim ayrı port ve ayrı kapı.
- Tanımlanmamış her uç 404'tür; API dinleyicisinde yönetim ucu yoktur, yönetimde API ucu yoktur.
- Host ve Origin denetimi her kapıda; joker CORS yok.
- Sağlayıcı anahtarları hiçbir yanıtta dönmez, kayda yazılmaz.
- Kişi anahtarları rastgele üretilir, bir kez gösterilir, SHA-256 özeti saklanır.
- SSRF: adres onay listesi, özel ağ/metadata engeli, yönlendirme takibi yok, DNS çözümlemesi dial anında yeniden denetlenir.
- Yalnız resmî API anahtarları; abonelik girişi, istemci taklidi, hesap/anahtar havuzlama yok.
- Varsayılan kayıt yalnız metadata; içerik kaydı kapalı, açılırsa süreli ve yalnız yerel, misafirlerde daima kapalı.
- Hatalı anahtar denemeleri geçici yasak ve denetim kaydı üretir.

Ayrıntılı tehdit modeli ve bilinen sınırlar: `docs/SECURITY.md`.

## Testler

```bash
go test ./...
go vet ./...
```

Testler gerçek anahtar ve para gerektirmez; sahte OpenAI ve Anthropic sunucuları kullanır. Kapsananlar: bayt korumalı geçiş, oturum sabitleme, yedekleme, 429/500/ret, kullanım verisi, eşzamanlı 50 istekte sağlayıcı limiti, Host/Origin, yönetim/API ayrımı, CSRF, davet tek kullanımı, eşleştirme ve anahtarın bir kez teslimi, imzalı istek ve replay reddi, bağlantı köprüsü, ücretsiz kaynak enjeksiyon direnci, cache, içerik kaydı ve ücretsiz kota.

## Eksikler ve sınırlar

Bunlar bilerek yapılmadı veya kısmi:

- **B14/B15**: küçük sınıflandırıcı ve geçmişten kademe önerisi yok.
- **C5/C6/C7/C9/C10/C11/C12/C13**: önbellek bozan değişiklik uyarısı, TTL seçimi, araç çıktısı kırpma, kısa yanıt üslubu, indirimli katman, batch kuyruğu, geçmiş özetleme, yerel-önce yükseltme yok.
- **A8/A9**: düzenli sağlık yoklaması ve model keşfi/ içe aktarma yok; sağlık yalnız hata sayacıyla.
- **D4**: sağlayıcı bazlı hız sınırı yok; kişi bazlı RPM/eşzamanlılık var.
- **E4**: önbellek isabet oranı genel; oturum/rota kırılımı ve ani düşüş alarmı yok.
- **E6**: içerik kaydı küresel opt-in; oturum bazlı değil.
- **F2/F4**: yan yana karşılaştırma ve geçmişte kural tekrarı yok.
- **G8**: OpenAI Responses ve Gemini biçimleri akışsız çalışır; akış (SSE) çevirisi yok (501 döner).
- **H15/H16**: tünel dinleyicisi ve kimlik başlığı var; Tailscale/Cloudflare kurulumunu siz yaparsınız. Cloudflare adlandırılmış tünel otomasyonu yok.
- **H18**: misafir öz hizmet sayfası yok; `/v1/usage/me` JSON'u var.
- **H19/H20**: gömülü ağ ve mDNS yok.
- **I10**: imzalı kurulum paketleri ve imzalı güncelleme yok (ücretli sertifika gerekir).
- **J10**: ücretsiz kaynakların süreli yeniden doğrulaması ve fark gösterimi yok.
- **Kişi sıfırlama aralığı**: alan saklanır ve gösterilir; limit penceresi şu an UTC gün/aydır.
- **Effort**: karar ve düşürme kaydedilir; sağlayıcıya `reasoning_effort`/thinking bütçesi olarak enjekte edilmesi yalnız çağıranın kendi parametreleriyle sınırlıdır.

## Lisans ve sorumluluk

Bu program bir yönlendiricidir; sağlayıcı sözleşmelerine uymak, faturaları ödemek ve misafirlerin içeriğinin nereye gittiğini bildirmek kullanıcının sorumluluğundadır. Ücret karşılığı paylaşım bazı sağlayıcı koşullarında yeniden satış sayılabilir. Yalnız resmî API anahtarları desteklenir.