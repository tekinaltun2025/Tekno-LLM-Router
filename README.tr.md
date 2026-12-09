# Tekno LLM Router

> Makinenizdeki tüm yapay zekâ uygulamaları için tek bir yerel API ucu, tek bir
> yönetim ekranı, adlandırılmış yönlendirme grupları, gerçek maliyet takibi ve
> katı limit denetimi.

**English documentation: [README.md](README.md)** · **Sürüm: `3.0.0`**

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go)](https://go.dev)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey)]()

---

## İçindekiler

- [Nedir](#nedir)
- [Ekran görüntüleri](#ekran-görüntüleri)
- [Neden kullanılır](#neden-kullanılır)
- [Hızlı başlangıç](#hızlı-başlangıç)
- [Sağlayıcılar](#sağlayıcılar)
- [Yönlendirme grupları (kendi model isimleriniz)](#yönlendirme-grupları-kendi-model-isimleriniz)
- [Model kontrolü ve maliyet araştırması](#model-kontrolü-ve-maliyet-araştırması)
- [İstemciler `/v1/models` listesinde ne görür](#istemciler-v1models-listesinde-ne-görür)
- [İstemci bağlantısı](#istemci-bağlantısı)
- [Basit ve Gelişmiş kip](#basit-ve-gelişmiş-kip)
- [Diğer bilgisayarlara paylaşım](#diğer-bilgisayarlara-paylaşım)
- [Limitler](#limitler)
- [Yedekleme: dışa ve içe aktarma](#yedekleme-dışa-ve-içe-aktarma)
- [Claude Code köprüsü](#claude-code-köprüsü)
- [Ücretsiz kaynaklar](#ücretsiz-kaynaklar)
- [Güvenlik modeli](#güvenlik-modeli)
- [Komut referansı](#komut-referansı)
- [Yapılandırma](#yapılandırma)
- [Kaynaktan derleme](#kaynaktan-derleme)
- [Paketler](#paketler)
- [Nasıl çalışır](#nasıl-çalışır)
- [Eksikler ve sınırlar](#eksikler-ve-sınırlar)
- [Sık sorulan sorular](#sık-sorulan-sorular)
- [Lisans](#lisans)

---

## Nedir

Tekno LLM Router, kendi makinenizde çalışan **tek bir bağımsız ikili dosyadır**
(binary). Size aynı port üzerinden **OpenAI uyumlu** (`/v1`), **Anthropic
uyumlu** ve **Gemini uyumlu** üç API sunar. Uygulamalarınız router'a bağlanır;
router sizin tanımladığınız sağlayıcılara gider.

```
┌──────────────┐   ┌────────────────┐   ┌───────────────────────┐
│ Claude Code  │   │  OpenWebUI     │   │  Cline / Continue     │
│ Cursor       │──▶│  Tekno Router  │──▶│  Anthropic / OpenAI   │
│ Hermes       │   │  127.0.0.1:8787│   │  Google / DashScope   │
│ betikleriniz │   └────────────────┘   │  OpenRouter / LM Studio│
└──────────────┘            │           │  Command Code          │
                            │           │  Claude Code (abonelik)│
                    ┌───────▼────────┐  └───────────────────────┘
                    │ Yönetim :8788  │
                    │ SQLite + JSON  │
                    └────────────────┘
```

Öne çıkan özellikler:

- **Tek binary, bağımlılık yok.** cgo yok, Node yok, Docker yok. SQLite gömülü.
- **Bulut hesabı gerekmez.** Anahtarlar, kullanım ve yapılandırma makinenizde kalır.
- **Üç API biçimi aynı anda.** OpenAI Chat Completions, Anthropic Messages ve
  Gemini `generateContent` aynı porttan kabul edilir.
- **Kendi yönlendirme isimleriniz.** `auto`, `code`, `chat`, `fast`, `best` veya
  istediğiniz herhangi bir isim; modelleri istediğiniz sıraya koyarsınız.
- **Gerçek maliyet verisi.** Resmî fiyat sayfaları 1M token başına fiyata çevrilir;
  her modelde yetenek ve ücret etiketi görünür.
- **Katı limitler.** Sağlayıcı ve kişi başı istek/token limitleri istek **yola
  çıkmadan** denetlenir; `429` + `Retry-After` döner.
- **Telemetri yok, kendiliğinden güncelleme yok, dışarıya haber verme yok.**

---

## Ekran görüntüleri

Temiz bir demo örneğinden alınmış gerçek ekran görüntüleri (kişisel veri yok).

### Genel bakış — bağlantı bilgileri, tek tıkla API anahtarı, kullanım kartları
![Genel bakış](docs/screenshots/tr-overview.png)

### Sağlayıcılar — model kontrolü, yenileme zamanlaması, kompakt kartlar
![Sağlayıcılar](docs/screenshots/tr-providers.png)

### Yönlendirme — adlandırılmış gruplar, yetenek ve ücret etiketli model ağacı
![Yönlendirme](docs/screenshots/tr-routing.png)

### Limitler — sağlayıcı başına istek/token limitleri
![Limitler](docs/screenshots/tr-limits.png)

### Ayarlar — özellik bayrakları ve tam yapılandırma dışa/içe aktarma
![Ayarlar](docs/screenshots/tr-settings.png)

### Mobil görünüm
<img src="docs/screenshots/tr-mobile.png" width="320" alt="Mobil görünüm">

---

## Neden kullanılır

| Sorun | Router'ın çözümü |
|---|---|
| Her uygulama için ayrı anahtar ve adres | Tek uç, tek anahtar, çok sağlayıcı |
| Hangi modele hangi iş verileceği belirsiz | Sıralı yedekli adlandırılmış gruplar |
| Sağlayıcı iş ortasında çöküyor | Gruptaki bir sonraki modele otomatik geçiş |
| Modelin gerçek maliyeti bilinmiyor | Resmî token fiyatları + yetenek/ücret etiketleri |
| Anahtar paylaşılınca kota tükeniyor | Anahtar başına istek/token limiti, hız, süre, iptal |
| Hassas metin için yerel model isteniyor | Yerel işaretli sağlayıcı; hassas istek dışarı çıkmaz |
| Her araç farklı API biçimi konuşuyor | OpenAI, Anthropic, Gemini girişleri tek portta |

---

## Hızlı başlangıç

### Windows (taşınabilir, kurulum yok)

1. [Releases](https://github.com/tekinaltun2025/Tekno-LLM-Router/releases)
   sayfasından `tekno-llm-router-<v>-windows-amd64.zip` indirin.
2. Herhangi bir klasöre çıkarın.
3. `TeknoLLMRouter\Tekno LLM Router.bat` dosyasına çift tıklayın.
4. Tarayıcı `http://127.0.0.1:8788` adresinde açılır.
5. **Yönetim parolası konsol penceresinde bir kez yazılır — kopyalayın.**

`Durdur.bat` ile kapatılır.

### Linux

```bash
tar xzf tekno-llm-router-<v>-linux-amd64.tar.gz
cd tekno-llm-router-<v>-linux-amd64
./install.sh              # ~/.local/bin + masaüstü kısayolu
./install.sh --service    # ayrıca systemd kullanıcı servisi
llm-router                # başlat (veya masaüstü simgesi)
```

### macOS

```bash
tar xzf tekno-llm-router-<v>-darwin-arm64.tar.gz
cd tekno-llm-router-<v>-darwin-arm64
./install.sh
xattr -dr com.apple.quarantine ~/.local/bin/llm-router   # Gatekeeper engellerse
llm-router
```

### İlk çalıştırma çıktısı

```
Tekno LLM Router 3.0.0
  API    : http://127.0.0.1:8787/v1
  Admin  : http://127.0.0.1:8788
  Config : /home/kullanici/.config/llm-router/config.json
  Data   : /home/kullanici/.local/share/llm-router
  Sharing: off

============================================================
  YÖNETİM PAROLASI — BİR KEZ GÖSTERİLİR, ŞİMDİ KAYDEDİN
  xxxx-xxxx-xxxx-xxxx
============================================================
```

Kaybettiyseniz: `llm-router --reset-admin`

---

## Sağlayıcılar

Yönetim → **Sağlayıcılar**.

### Anahtar ekleme

1. Anahtarı **API anahtarı** alanına yapıştırıp **Kaydet**'e basın (veya ortam
   değişkeninde tutup adını **Env** alanına yazın — CI için önerilir).
2. **Test** ile doğrulayın. Özel sağlayıcı adresi ancak başarılı testten sonra
   etkinleştirilebilir.
3. **Etkin** kutusunu işaretleyin.

Anahtarlar varsa işletim sistemi anahtarlığında (`secret-tool` / macOS
`security`), yoksa `master.key` ile şifrelenmiş yerel kasada (`0600`) tutulur.
**Hiçbir uç anahtarı geri döndürmez** — yalnız son dört karakter görünür.

### Hazır kartlar

Anthropic · OpenAI · Google Gemini · Alibaba DashScope (International) ·
OpenRouter · LM Studio (yerel) · **Claude Code (abonelik köprüsü)** · herhangi bir
OpenAI veya Anthropic uyumlu özel adres.

### Kompakt kartlar

Liste önce **çalışan sağlayıcıları** gösterir (etkin + anahtar var), gerisini
*Diğer sağlayıcılar* altında toplar. Her kart tek satırdır; **Düzenle** ile
ayrıntıları açılır. **Kaldır** sağlayıcıyı varsayılan durumuna döndürür (özel
sağlayıcılar silinir).

---

## Yönlendirme grupları (kendi model isimleriniz)

Yönetim → **Yönlendirme tablosu**. Bu, ürünün çekirdeğidir.

```
┌ Grup adı ──────────────────────────────────────────────────┐
│  auto   [Hata olursa sonrakine geç ▾]                      │
│  code   [Hata olursa sonrakine geç ▾]                      │
│  chat   [Her istekte sıradaki ▾]                           │
└────────────────────────────────────────────────────────────┘
```

**Grup oluştur** → isim yaz (`code`, `chat`, `auto`, `Kod Yazma`, …) → **Ekle**.
İsimlerde Türkçe harf, rakam, boşluk, nokta, tire ve alt çizgi geçerlidir
(en çok 40 karakter). `✓` / `+` düğmeleriyle model eklenir, **Yeniden adlandır**
ile isim değişir, **Kaldır** ile grup silinir.

**Doldur** → grubu seç, sağdaki sağlayıcı ağacında modelin yanındaki **+**'ya bas.

**Sıra önemlidir** → soldaki liste numaralıdır:

| # | Model | Yetenek | Ücret | İşlemler |
|---|---|---|---|---|
| 1 | Claude Haiku 5.5 | temel · hızlı | ekonomik | ⤒ ↑ ↓ Çıkar |
| 2 | Qwen 3.7 Plus | dengeli | ekonomik | ⤒ ↑ ↓ Çıkar |

- **1. sıradaki birincil**, sonrakiler sırayla yedektir.
- **⤒** modeli doğrudan en başa taşır, **↑ ↓** birer adım kaydırır.
- **Yalnızca listedeki modeller kullanılır.** Hepsi başarısız olursa istek hata
  verir; liste dışına çıkılmaz.

### Grup davranışı

| Mod | Anlamı |
|---|---|
| **Hata olursa sonrakine geç** | Önce #1; hata/429/zaman aşımında #2, sonra #3… |
| **Her istekte sıradaki** | Round-robin: her istek bir sonraki modelden başlar |
| **Rastgele** | Her istekte gruptan rastgele bir model |

### Otomatik oluştur

**Otomatik oluştur**, etkin modellerden standart grupları kurar:

| Grup | İçerik |
|---|---|
| `auto` | kullanılabilir tüm modeller, en yüksek yetenek önce |
| `code` | adında code olanlar + en yüksek yetenekli modeller |
| `chat` | kod dışı dengeli/ekonomik modeller |
| `fast` | hızlı işaretli modeller |
| `best` | yalnız en yüksek yetenekli modeller |

Aynı isimli gruplar güncellenir, diğerlerine dokunulmaz.

### İstemci grubu nasıl seçer

**Grup adını `model` alanına yazın**:

```json
{ "model": "code", "messages": [{ "role": "user", "content": "bunu refactor et" }] }
```

`model: "code"` → yalnızca `code` grubundaki modeller. Somut bir model kimliği
yazarsanız gruplar devre dışı kalır.

---

## Model kontrolü ve maliyet araştırması

İkisi de **Sağlayıcılar** ekranındadır.

### Modelleri dene

**Modelleri dene**

1. Her etkin sağlayıcının `/models` listesini tazeler (yeni modeller eklenir).
2. Her modeli küçük bir gerçek istekle dener.
3. Başarısız olan veya listeden kalkan modelleri devre dışı bırakır.
4. Bunları **tüm yönlendirme gruplarından** ve eski yedek zincirlerinden çıkarır;
   hiçbir yerde ölü model kalmaz.
5. Yeni modelleri uygun gruplara ekler (`code` → kod modelleri, `fast` → hızlı
   modeller…) ve aynı sağlayıcıdan model içeren gruplara iliştirir.

**Zamanlama:** *Her (dakika)* — `0` kapalı, `60` saatte bir. İlerleme canlı
görünür (`Kontrol ediliyor: 12/99`).

> Maliyet uyarısı: model başına bir küçük istek atar, kota tüketebilir.

### Maliyet araştır

**Maliyet araştır**, resmî kaynaklardan gerçek 1M token fiyatlarını okur:

| Kaynak | Nereden |
|---|---|
| Command Code | `commandcode.ai/docs/resources/pricing-limits` (gömülü model tablosu) |
| OpenRouter | `openrouter.ai/api/v1/models` |

Güncellenen her modele giriş/çıkış/cache fiyatı ve doğrulama tarihi yazılır.
Diğer sağlayıcılar için fiyat elle girilmelidir; sayfaları güvenilir okunamıyor
ve yanlış fiyat yazmak hiç yazmamaktan kötüdür.

### Etiketler

Her model satırında iki bağımsız etiket vardır:

| Etiket | Değerler | Anlamı |
|---|---|---|
| **Yetenek** | en yüksek / dengeli / temel (+ hızlı / yavaş) | model sınıfı, isim hiyerarşisinden (`opus`/`max`/`ultra` > `sonnet`/`pro` > `flash`/`lite`/`mini`) |
| **Ücret** | ücretsiz / abonelik / en iyi fiyat / ekonomik / normal / pahalı | giriş+çıkış fiyat ortalaması (1M token) |

---

## İstemciler `/v1/models` listesinde ne görür

Sıra seçim kolaylığı için şöyledir:

1. **Önce yönlendirme gruplarınız** (`code`, `chat`, `auto`…) — `owned_by: tekno-route`
2. Klasik kısayollar: `auto/ekonomik`, `auto/dengeli`, `auto/en-iyi`
3. **Tüm etkin sağlayıcıların etkin modelleri**, `sağlayıcı/model` biçiminde
   (ör. `anthropic/claude-sonnet-5-5`), sağlayıcı adı `owned_by` alanında

**Kapalı sağlayıcıların modelleri listelenmez** — ölü kayıt görünmez.

Gemini istemcileri aynı sırayı `GET /v1beta/models` üzerinden alır
(`name: models/…`, görünen ad sağlayıcı adıyla önekli).

---

## İstemci bağlantısı

Önce anahtar oluşturun: **Genel bakış → API anahtarı üret** (tek tıkla, aynı
zamanda yerel ağa açar) veya **Paylaşım → Kişi / uygulama ekle**. Anahtar bir kez
gösterilir.

### OpenAI uyumlu istemciler

- Base URL: `http://127.0.0.1:8787/v1`
- API anahtarı: `llmr_...`
- Model: grup adı (`code`, `chat`, `auto`) veya somut kimlik

**OpenCode** (`opencode.json`):

```json
{
  "$schema": "https://opencode.ai/config.json",
  "provider": {
    "tekno": {
      "npm": "@ai-sdk/openai-compatible",
      "options": { "baseURL": "http://127.0.0.1:8787/v1", "apiKey": "llmr_..." },
      "models": { "auto": { "name": "Tekno auto" }, "code": { "name": "Tekno code" } }
    }
  },
  "model": "tekno/auto"
}
```

**Cline / Continue / OpenWebUI / Hermes**: *OpenAI Compatible* seçin, base URL ve
anahtarı girin, model alanına `auto` yazın.

### Anthropic uyumlu istemciler

```bash
export ANTHROPIC_BASE_URL=http://127.0.0.1:8787
export ANTHROPIC_API_KEY=llmr_...
export ANTHROPIC_MODEL=auto
claude
```

### Gemini uyumlu istemciler

Base URL `http://127.0.0.1:8787`, anahtar `llmr_...`, model `auto`.

### curl

```bash
curl http://127.0.0.1:8787/v1/chat/completions \
  -H 'Authorization: Bearer llmr_...' \
  -H 'Content-Type: application/json' \
  -H 'X-LLM-Session-Id: benim-oturumum' \
  -d '{"model":"auto","messages":[{"role":"user","content":"Merhaba"}]}'
```

### Akış (streaming)

Üç biçimde de `"stream": true` ile SSE alınır.

### Yanıt başlıkları

`X-LLM-Request-Id` · `X-LLM-Provider` · `X-LLM-Model` · `X-LLM-Model-ID` ·
`X-LLM-Task` · `X-LLM-Tier` · `X-LLM-Effort` · `X-LLM-Rule` · `X-LLM-Reason` ·
`X-LLM-Attempts` · `X-LLM-Cache` · `X-LLM-Warning-B64`

---

## Basit ve Gelişmiş kip

Yönetim ekranının üst çubuğunda **Basit | Gelişmiş** anahtarı vardır. Seçim sunucuda saklanır (`ui_mode`); böylece her tarayıcıda aynı kipte açılırsınız. Yeni kurulum ve bu ayarı taşımayan eski yedekler **Basit** kipte açılır.

- **Basit** kip yan menüyü gizler ve tek bir pano gösterir: durum ve API adresi, ağ paylaşımı aç/kapat, API anahtarları (göster, kopyala, duraklat, sil, yeni oluştur), bugün ve bu ayın kullanımı ile 14 günlük grafik, kotalar, sağlayıcılar (aç/kapat ve "Anahtar ekle") ve birkaç temel ayar (`auto` istekleri için varsayılan kalite, tema, yedek indirme, parola değiştirme). Gerisi "Gelişmiş'te aç" ile tek tık uzaklıktadır.
- **Gelişmiş** kip, on bölümün tamamını (sağlayıcılar, yönlendirme tablosu, istek akışı, limitler, paylaşım, ...) içeren tam arayüzdür.

Kip yalnız neyin gösterileceğini değiştirir; yapılandırmanızı asla değiştirmez ya da sıfırlamaz.

API anahtarları **duraklatılabilir** (geri alınabilir, anahtar listede kalır) ya da **silinebilir** (kalıcı). Master anahtar yalnız yenilenir.

## Diğer bilgisayarlara paylaşım

### Yerel ağ (tek tık)

**Genel bakış → API anahtarı üret**

1. Yerel ağ arayüzünüzü ve IP'nizi bulur (`192.168.x.x`).
2. API'yi o arayüzde yerel ağa açar.
3. **İsimli** bir API anahtarı üretir.
4. URL'yi, anahtarı ve hazır `curl` örneğini gösterir.

Her anahtarın bir adı, öneki, son kullanım zamanı ve **Sil** düğmesi vardır.
Anahtarlar silinmediği sürece çalışır; son anahtarı da silerseniz yerel ağ
erişimi kendiliğinden kapanır.

`http://<sunucu-ip>:8787/v1` aynı Wi-Fi/yerel ağdaki her makineden erişilebilir.
Yönetim ekranı (`8788`) **yalnız loopback'te kalır**.

### İnternet

**Paylaşım** → mod *internet*, tünel sağlayıcısı (Tailscale / Cloudflare /
özel), TLS sertifikası ve kimlik başlığı. Bu kısmın kurulumu sizde; router
dinleyiciyi ve başlık doğrulamasını sağlar.

> TLS'siz yerel ağ paylaşımı düz HTTP'dir. Aynı ağdaki biri trafiği okuyabilir.
> Güvenilir ev ağında kabul edilebilir, misafir Wi-Fi'da değil.

---

## Limitler

Yönetim → **Limitler**. Sağlayıcı ve kişi başına:

- dakika / gün / ay başına istek
- gün / ay başına token
- eşzamanlılık
- anahtar başına hız, son kullanma, izinli modeller

Denetim atomiktir ve sağlayıcı çağrısından **önce** yapılır. Limit dolduğunda
sıradaki izinli yedeğe geçilir; yoksa `429` + `Retry-After` döner.

---

## Yedekleme: dışa ve içe aktarma

Yönetim → **Ayarlar → Yedekleme**.

- **Dışa aktar**: tek JSON dosyasında sağlayıcılar, modeller, yönlendirmeler,
  limitler, özellik bayrakları, sağlayıcı sırları (şifreli) ve kişi anahtarları
  (yalnız SHA-256 özeti — düz anahtar dosyada yok).
- **İçe aktar**: iki mod
  - **Birleştir (mevcutları koru)** — dosyadakiler eklenir/güncellenir, gerisi kalır.
  - **Tamamen değiştir** — yapılandırma dosyadaki hâle gelir (onay ister).

Geçersiz dosya, hiçbir şey değişmeden reddedilir.

---

## Claude Code köprüsü

**Claude aboneliğini** token kopyalamadan router üzerinden kullanın.

```
İstemci → router :8787 → claude-bridge :8791 → claude CLI (sizin oturumunuz)
```

- Resmî, değiştirilmemiş `claude` ikilisini `-p` ile çalıştırır.
- *Sizin* abonelik oturumunuzu kullanır; OAuth token'ı çıkarılmaz/saklanmaz.
- Alt süreçten `ANTHROPIC_API_KEY` temizlenir, token başına faturalanmazsınız.
- Araçlar kapalıdır (`--tools ""`) ve köprü yalnız `127.0.0.1`'e bağlanır.

Gereken: `claude` kurulu ve giriş yapılmış olmalı.

```bash
claude --version
claude auth status     # loggedIn: true
systemctl --user status llm-router-claude-bridge
curl -s http://127.0.0.1:8791/health
```

Modeller `claudecode/haiku|sonnet|opus` olarak görünür.

⚠️ **Önce bunu okuyun.** Anthropic şartları abonelik OAuth'unu Claude Code ve
Anthropic'in kendi uygulamaları için öngörür; üçüncü taraf yönlendirme için
değil. Bu köprü **kişisel, tek kullanıcılı, yerel** kullanım içindir. Açık ağa
çıkarmayın, paylaşmayın; sağlayıcı bu erişimi kısıtlama hakkını saklı tutar.
Her istek yeni bir `claude` süreci başlatır (~2–4 sn) ve Claude Code sistem
bağlamını taşır (~80 bin prompt token), bu yüzden abonelik limiti API'ye göre çok
daha hızlı tükenir.

Ayrıntı: [docs/CLAUDE-CODE.md](docs/CLAUDE-CODE.md)

---

## Ücretsiz kaynaklar

Yönetim → **Ücretsiz kaynaklar**: tek düğme internette (Hacker News, GitHub,
resmî dizinler) kalıcı/geçici ücretsiz sağlayıcı ve modelleri tarar, güven
sınıflaması yapar, güvenli olanları anahtar girerek eklemenizi sağlar. Topluluk
sonuçları yalnız referans olarak gösterilir.

---

## Güvenlik modeli

| Kontrol | Davranış |
|---|---|
| Dinleme adresi | API ve yönetim varsayılan `127.0.0.1`; yerel ağ paylaşımı açık istek gerektirir |
| Yönetim izolasyonu | Ayrı port, ayrı kapı, yalnız loopback |
| Kimlik doğrulama | argon2id parola, oturum çerezi, her yazma işleminde CSRF |
| Host / Origin | Doğrulanır; sahte `Host` → `421` |
| Anahtarlar | İşletim sistemi anahtarlığı veya `master.key` ile şifreli kasa, `0600`; asla geri döndürülmez |
| Kişi anahtarları | Yalnız SHA-256 özeti, oluşturulurken bir kez gösterilir |
| Kayıt | İçerik kaydı isteğe bağlı, varsayılan yalnız metadata |
| Ağ | Telemetri yok, kendiliğinden güncelleme yok, yalnız tanımlı sağlayıcılara çıkış |

---

## Komut referansı

```bash
llm-router                     # başlat
llm-router --version           # sürüm
llm-router --reset-admin       # yeni yönetim parolası (bir kez yazılır)
llm-router --config <yol>      # farklı yapılandırma dosyası
llm-router --data <dizin>      # farklı veri dizini
```

Paketteki diğer ikililer:

| İkili | Görev |
|---|---|
| `llm-router` | Router'ın kendisi |
| `llm-router-connect` | İkinci makineyi eşleştirme, imzalı istek, SPKI pinleme |
| `claude-bridge` | Yerel Claude abonelik köprüsü (`127.0.0.1:8791`) |

`llm-router-connect`:

```bash
llm-router-connect pair --server http://192.168.1.10:8787 --invite <davet> --name laptop
llm-router-connect run
llm-router-connect status
```

---

## Yapılandırma

| Yol | İçerik |
|---|---|
| `~/.config/llm-router/config.json` | Sağlayıcılar, modeller, yönlendirmeler, limitler, bayraklar (`0600`) |
| `~/.local/share/llm-router/router.db` | Kullanım, oturumlar, kişi anahtarları |
| `~/.local/share/llm-router/master.key` | 32 baytlık şifreleme anahtarı (ilk çalıştırmada üretilir, `0600`) |
| Windows | `%USERPROFILE%\.config\llm-router\` · `%USERPROFILE%\.local\share\llm-router\` |

`config.json` **ve** `master.key` birlikte taşınmalıdır — anahtar olmadan kayıtlı
sağlayıcı sırları çözülemez. En temiz taşıma: **Ayarlar → Dışa / İçe aktar**.

Önemli alanlar:

| Alan | Anlamı |
|---|---|
| `api_host` / `api_port` | API dinleyicisi (varsayılan `127.0.0.1:8787`) |
| `admin_host` / `admin_port` | Yönetim dinleyicisi (varsayılan `127.0.0.1:8788`) |
| `sharing.mode` | `off` · `network` · `internet` |
| `sharing.interface` / `allowed_cidrs` | Hangi arayüz/CIDR API'ye erişebilir |
| `routing.routes[]` | Adlandırılmış gruplar: `{name, models[], mode}` |
| `routing.rules[]` | Eski 5×3 görev/kademe tablosu |
| `features.model_check_minutes` | Otomatik model kontrolü aralığı (`0` = kapalı) |

---

## Kaynaktan derleme

Go 1.27+ gerekir (cgo gerekmez).

```bash
git clone https://github.com/tekinaltun2025/Tekno-LLM-Router
cd Tekno-LLM-Router
go mod verify
make build        # llm-router, llm-router-connect, claude-bridge
make test         # tüm test paketi
make cross        # tüm platformlara çapraz derleme (dist/)
./scripts/package.sh   # sürümlü Windows/Linux/macOS paketleri
```

Sürüm `VERSION` dosyasındadır; `./scripts/bump-version.sh` yama numarasını artırır.

---

## Paketler

| Dosya | Platform |
|---|---|
| `tekno-llm-router-<v>-windows-amd64.zip` | Windows 10/11 x64 |
| `tekno-llm-router-<v>-windows-arm64.zip` | Windows ARM64 |
| `tekno-llm-router-<v>-linux-amd64.tar.gz` | Linux x64 |
| `tekno-llm-router-<v>-linux-arm64.tar.gz` | Linux ARM64 |
| `tekno-llm-router-<v>-darwin-amd64.tar.gz` | macOS Intel |
| `tekno-llm-router-<v>-darwin-arm64.tar.gz` | macOS Apple Silicon |
| `tekno-llm-router-<v>-all-platforms.zip` | Hepsi |
| `SHA256SUMS.txt` | Bütünlük özetleri |

İkililer imzasızdır; Windows SmartScreen ve macOS Gatekeeper uyarabilir.

---

## Nasıl çalışır

```
istek ──▶ ayrıştır (OpenAI | Anthropic | Gemini)
      ──▶ anahtarı doğrula → kişi/uygulama
      ──▶ limit denetimi (istek, token, hız, eşzamanlılık)
      ──▶ yönlendirme kararı
            ├─ somut model kimliği  → o model
            ├─ adlandırılmış grup   → grubun sıralı modelleri
            └─ auto/*               → eski 5×3 tablo
      ──▶ yetenek filtresi (vision, tools, thinking, bağlam)
      ──▶ gövdeyi sağlayıcının biçimine çevir
      ──▶ üst sağlayıcıya çağrı; hata olursa sıradaki adaya geç
      ──▶ yanıtı çağıranın biçimine geri çevir
      ──▶ kullanım, token, süre ve karar gerekçesini kaydet
```

- Biçim çevirisi düşünme bloklarını, araç kimliklerini ve önbellek işaretlerini korur.
- Taşınamayan parametreler **görünür uyarı** üretir; sessizce kaybolmaz.
- Karar (sağlayıcı, model, kural, gerekçe, denemeler) istek başına kaydedilir ve
  **İstek akışı** ekranında görünür.

---

## Eksikler ve sınırlar

Dürüstçe listelenmiştir; hiçbiri tamamlanmış gibi gösterilmez.

- **B14/B15** — küçük sınıflandırıcı ve geçmişten kademe önerisi yok.
- **C5–C13** — önbellek bozan değişiklik uyarısı, TTL seçimi, araç çıktısı kırpma,
  kısa yanıt üslubu, indirimli katman, batch kuyruğu, geçmiş özetleme, yerel-önce
  yükseltme yok.
- **A8/A9** — sağlık hata sayacına dayanır; elle/zamanlanmış model kontrolü dışında
  düzenli yoklama yok.
- **D4** — sağlayıcı bazlı hız sınırı yok (kişi bazlı RPM/eşzamanlılık var).
- **E4** — önbellek isabet oranı genel; oturum/rota kırılımı yok.
- **E6** — içerik kaydı küresel opt-in, oturum bazlı değil.
- **G8** — OpenAI Responses ve Gemini akışsız çalışır; bu iki biçimde SSE çevirisi
  yok (`501`).
- **I10** — imzalı kurulum paketi ve imzalı güncelleme yok.
- **J10** — ücretsiz kaynakların süreli yeniden doğrulaması yok.
- **Maliyet araştırması** yalnız Command Code ve OpenRouter'ı kapsar.
- **Yetenek etiketleri** model isimlendirmesinden gelir, benchmark değil.
- **Yönlendirme gruplarının** kendi limitleri yok; limitler sağlayıcı/kişi bazlı.

---

## Sık sorulan sorular

**İnternet gerekir mi?** Yalnız tanımladığınız sağlayıcılara ulaşmak için. Başka
hiçbir yere bağlanılmaz.

**Birkaç kişi kullanabilir mi?** Evet — her kişi/uygulama için kendi limitleriyle
anahtar oluşturun.

**API anahtarım depoda mı?** Hayır. Anahtarlar makinenizdeki `config.json` /
`router.db` içinde şifreli durur; depoda kişisel veri yoktur.

**`auto` neden her seferinde başka model seçiyor?** Eski tabloyu (veya grup
sıranızı) kullanır. Tam kontrol için adlandırılmış grup kullanın.

**Aynı anahtarı iki makinede kullanabilir miyim?** Evet, ikisi de router'a
ulaşabiliyorsa (`network` modu + anahtar).

**LM Studio ile çevrimdışı çalışır mı?** Evet — LM Studio `127.0.0.1:1234`
adresinde normal bir sağlayıcıdır.

**Yeni makineye nasıl taşırım?** Paketi kurun, eski makinede **Ayarlar → Dışa
aktar**, yenisinde **İçe aktar**.

---

## Lisans

[LICENSE](LICENSE) dosyasına bakın. Kullanım riski size aittir; garanti yoktur.
Sağlayıcı şartları ve fiyatları sizin sorumluluğunuzdadır.
