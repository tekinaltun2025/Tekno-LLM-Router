# Tekno LLM Router

> Makinenizdeki tüm yapay zekâ uygulamaları için tek bir yerel API ucu, tek bir
> yönetim ekranı, adlandırılmış yönlendirme grupları, gerçek maliyet takibi ve
> katı limit denetimi.

**English documentation: [README.md](README.md)** · **Sürüm: `4.8.0`**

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
- [Komut satırı ve metin arayüzü](#komut-satırı-ve-metin-arayüzü)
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

**Tarayıcı arayüzü** (Masaüstü ve Masaüstü + CLI paketleri)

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

**Komut satırı ve metin arayüzü** — `llm-router tui` ve `llm-router <komut>` (CLI ve Masaüstü + CLI paketleri). Uydurma veriyle doldurulmuş bir demo örneğinden alındı.

### Metin arayüzü — günlük ve aylık grafikler, sayı kutuları, sıralamalar, canlı istekler
![Metin arayüzü: pano](docs/screenshots/tr-tui-dashboard.png)

### Metin arayüzü — anahtarlar, sağlayıcılar, yönlendirme ve istekler sekmeleri
<table>
<tr>
<td><img src="docs/screenshots/tr-tui-keys.png" alt="Metin arayüzü: anahtarlar sekmesi"></td>
<td><img src="docs/screenshots/tr-tui-providers.png" alt="Metin arayüzü: sağlayıcılar sekmesi"></td>
</tr>
<tr>
<td><img src="docs/screenshots/tr-tui-routing.png" alt="Metin arayüzü: yönlendirme sekmesi"></td>
<td><img src="docs/screenshots/tr-tui-requests.png" alt="Metin arayüzü: istekler sekmesi"></td>
</tr>
</table>

### Komut satırı — `status`, `keys list`, `requests`
![Komut satırı](docs/screenshots/tr-cli-commands.png)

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

### Paket seçimi

Her yayında aynı yönlendirici üç paket türüyle gelir. Aralarındaki tek fark hangi arayüzlerin pakette olduğudur (API, veri klasörü ve özellikler aynıdır):

| Paket | İçerik | Ne zaman seçilir |
|---|---|---|
| **Masaüstü + CLI** (`desktop-cli`) — önerilen | sunucu + tarayıcı yönetim ekranı + terminal arayüzü (`llm-router tui` ve komutlar) | ikisini de istiyorsanız ya da emin değilseniz |
| **Masaüstü** (`desktop`) | sunucu + tarayıcı yönetim ekranı; komut satırı yok | yalnız tarayıcı kullanacaksanız |
| **CLI** (`cli`) | sunucu + terminal arayüzü; **tarayıcı arayüzü yok** (yönetim adresi düz metin bir açıklama verir) | ekransız makineler, SSH oturumları, asgari kurulum |

Paket türü dosya adında yazar: `tekno-llm-router-<v>-<paket>-<os>-<arch>.zip` (Windows) ya da `.tar.gz` (Linux, macOS); örneğin `tekno-llm-router-<v>-desktop-cli-linux-amd64.tar.gz`. Paket türü; sunucu açılışında, `llm-router status` çıktısında, metin arayüzünde (Ayarlar → Hakkında) ve `llm-router help` başlığında görünür; `llm-router --version` yalnız sürüm numarasını yazar.

### Kurulum dosyaları (en kolayı)

| Sistem | Dosya | Paket türü seçimi |
|---|---|---|
| Windows 10/11 (x64 ve ARM64) | `tekno-llm-router-<v>-windows-setup.exe` | kurulumdaki **Paket türü** sayfasında |
| macOS 13 ve sonrası (Intel ve Apple Silicon) | `tekno-llm-router-<v>-macos.pkg` | kurulumdaki **Özelleştir** adımında |
| Debian / Ubuntu | `tekno-llm-router-<paket>_<v>_<amd64\|arm64>.deb` | her paket türü ayrı dosya |
| Fedora / RHEL / openSUSE | `tekno-llm-router-<paket>-<v>-1.<x86_64\|aarch64>.rpm` | her paket türü ayrı dosya |

- **Windows:** yalnız geçerli kullanıcıya, yönetici izni istemeden `%LOCALAPPDATA%\Programs\TeknoLLMRouter` klasörüne kurar; Başlat menüsü kısayolları ve kaldırıcı ekler (Ayarlar → Uygulamalar). CLI içeren paket türleri klasörü kullanıcı PATH'ine ekler. Kurulumda **Windows açılınca arka planda otomatik başlat** kutusu vardır (varsayılan açık; pencere ve tarayıcı açmadan yalnız sunucuyu başlatan bir `Run` kaydı ekler) ve kurulum bitince router hemen başlatılır; sessiz kurulum: `setup.exe /S /EDITION=desktop|cli|desktop-cli`, başlangıç kaydı istemezseniz `/AUTOSTART=0` ekleyin. Paket türünü değiştirmek için kurulumu yeniden çalıştırın. Kurulum dosyası imzasızdır: SmartScreen "Windows bilgisayarınızı korudu" derse **Ek bilgi → Yine de çalıştır**'a basın.
- **macOS:** `llm-router`'ı `/usr/local/bin` altına, uygulamaları `/Applications` altına kurar (parolanızı sorar). Paket imzasızdır: macOS engellerse **Sistem Ayarları → Gizlilik ve Güvenlik** bölümünde **Yine de Aç**'a basın. Kaldırma: `sudo /usr/local/lib/tekno-llm-router/uninstall.sh`.
- **Linux:** `sudo apt install ./tekno-llm-router-desktop-cli_<v>_amd64.deb` ya da `sudo dnf install ./tekno-llm-router-desktop-cli-<v>-1.x86_64.rpm`. `/usr/bin` altına kurar; menü girdileri ve etkinleştirilmemiş bir systemd kullanıcı birimi ekler (`systemctl --user enable --now llm-router`). Başka bir paket türünü kurmak mevcut olanın yerini alır (Fedora'da `dnf install --allowerasing` kullanın).
- Kaldırma ayarlarınızı ve verilerinizi silmez (`~/.config/llm-router`, `~/.local/share/llm-router`; Windows'ta `%USERPROFILE%` altında).
- **Yönetim parolası:** ilk kurulumda parolayı siz belirlersiniz; rastgele üretilip gösterilen parola yoktur. Tarayıcıda `http://127.0.0.1:8788` ilk açılınca "Yönetim parolasını belirleyin" ekranı gelir (CLI paketinde: `llm-router tui` ya da `llm-router password`). Sonradan **Ayarlar → Parola değiştir** ile değiştirirsiniz. Unuttuysanız **Yönetim parolasını sıfırla** kısayolunu (Başlat menüsü, uygulama menüsü ya da macOS'ta `Tekno LLM Router Reset Password` uygulaması) kullanın ya da terminalde `llm-router --reset-admin` yazın; açılan terminal yeni parolayı sorar ve router çalışırken bile hemen geçerli olur. CLI içeren paket türleri aynı makinede parola istemez.

### Windows (taşınabilir, kurulum yok)

1. [Releases](https://github.com/tekinaltun2025/Tekno-LLM-Router/releases)
   sayfasından `tekno-llm-router-<v>-<paket>-windows-amd64.zip` indirin.
2. Herhangi bir klasöre çıkarın.
3. **Masaüstü / Masaüstü + CLI:** `TeknoLLMRouter\Tekno LLM Router.exe` dosyasına çift tıklayın. Hiçbir pencere açılmaz: yönlendirici arka planda başlar (günlük: `data\llm-router.log`), tarayıcı `http://127.0.0.1:8788` adresinde açılır.
   **CLI:** `TeknoLLMRouter\Tekno LLM Router.bat` dosyasına çift tıklayın; metin arayüzü aynı pencerede açılır (tarayıcı açılmaz).
4. **Yönetim parolasını ilk açılışta tarayıcıda belirlersiniz.** Unuttuysanız `Yonetim parolasini sifirla.bat` dosyasına çift tıklayın (Masaüstü / Masaüstü + CLI); açılan pencere yeni parolayı sorar.
   (CLI aynı makinede parola istemez; bkz. [Komut satırı](#komut-satırı-ve-metin-arayüzü).)

Masaüstü + CLI paketinde ayrıca `Tekno LLM Router Terminal.bat` vardır: gerekirse sunucuyu arka planda başlatır ve metin arayüzünü açar.

`Durdur.bat` ile kapatılır.

### Linux

```bash
tar xzf tekno-llm-router-<v>-<paket>-linux-amd64.tar.gz
cd tekno-llm-router-<v>-<paket>-linux-amd64
./install.sh              # ~/.local/bin + masaüstü kısayolu
./install.sh --service    # ayrıca systemd kullanıcı servisi
llm-router                # başlat (veya masaüstü simgesi)
llm-router tui            # CLI / Masaüstü + CLI: metin arayüzü
```

CLI paketinde masaüstü simgesi bir terminal penceresinde metin arayüzünü açar (sunucu çalışmıyorsa önce başlatır).

### macOS

```bash
tar xzf tekno-llm-router-<v>-<paket>-darwin-arm64.tar.gz
cd tekno-llm-router-<v>-<paket>-darwin-arm64
./install.sh
xattr -dr com.apple.quarantine ~/.local/bin/llm-router   # Gatekeeper engellerse
llm-router
```

### İlk çalıştırma çıktısı

```
Tekno LLM Router 4.8.0
  Edition: Desktop + CLI
  API    : http://127.0.0.1:8787/v1
  Admin  : http://127.0.0.1:8788
  Config : /home/kullanici/.config/llm-router/config.json
  Data   : /home/kullanici/.local/share/llm-router
  Sharing: off
  Yönetim parolası henüz belirlenmedi: http://127.0.0.1:8788 adresini açıp belirleyin (ya da: llm-router password).
```

Parolayı ilk açılışta siz belirlersiniz (en az 6 karakter). Unuttuysanız: `llm-router --reset-admin` (terminalde yeni parolayı sorar).

CLI paketinde kutu, tarayıcı adresi yerine `llm-router tui` komutunu gösterir.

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

Sağlayıcıda **Yeni modelleri kendiliğinden ekle** kapatılınca
(`llm-router providers auto-add <kimlik> off`, terminal arayüzünde `N`) model
denetimi ve otomatik keşif o sağlayıcıya model eklemez. Elle keşif yine ekler.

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

### Yalnız ücretsiz

Bir grupta **Yalnız ücretsiz** açılınca (`llm-router routes free-only <ad> on`,
terminal arayüzünde `F`) yalnız yerel ve ücretsiz modeller kullanılır. Ücretli,
abonelik ve kredili modeller ile yalnızca fiyatı bilinmediği için ücretsiz
görünenler ve ücret türü `credit` ya da `subscription` olan yerel adresli
sağlayıcılar atlanır. Hiçbiri kalmazsa istek hata döner; ücretli modele düşülmez.
Denetim modelin sınıfına dayanır: ücret türü `free` olan sağlayıcı ya da sizin
“ücretsiz” işaretlediğiniz model, sonradan ücretli olsa da geçer.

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

## Komut satırı ve metin arayüzü

*Bu bölüm **CLI** ve **Masaüstü + CLI** paketlerinde geçerlidir. **Masaüstü** paketinde `llm-router <komut>` tek satırlık bir açıklama yazıp 2 koduyla çıkar (sunucu başlatma, `--version` ve `--reset-admin` her zamanki gibi çalışır).*

`llm-router`'ı komutla çalıştırmak (argümansız değil) **zaten çalışan** yönlendiriciyi terminalden yönetir. Yalnız yönetim API'siyle (`/admin/api/*`) konuşur, tarayıcının yaptığı gibi; `router.db`'yi açmaz, `config.json`'a yazmaz. Yani tarayıcı, komut satırı ve metin arayüzü hep aynı yönlendiriciyi gösterir ve değiştirir. Bkz. [ekran görüntüleri](#ekran-görüntüleri).

```bash
llm-router status                      # sürüm, çalışma süresi, adresler, bugün / bu ay, sağlık sorunları
llm-router usage --metric tokens       # günlük ve aylık çubuk grafik, en çok kullanılan model / sağlayıcı / anahtar
llm-router keys add uygulamam          # ayrıca: list pause resume delete show reset master
llm-router providers set-key openai    # anahtarı (gizli) sorar; ayrıca: list test enable disable delete-key discover auto-add subscription billing session-header
llm-router models disable bir-model    # ayrıca: list enable add hide unhide remove free unfree
llm-router routes show "Hızlı Yol"     # ayrıca: list mode free-only fallback background
llm-router routes mode "Hızlı Yol" balanced   # önce ücretsiz, sonra abonelik, yerel, en son kredi
llm-router status parked               # kotası bitip bekleyen modeller; ayrıca: status unpark <model|all>
llm-router quota --refresh             # sağlayıcı başına kalan kota; ayrıca: quota interval <dakika|0>
llm-router requests --errors           # ayrıca: requests show <kimlik>
llm-router settings set language tr    # ayrıca: get; default-tier, ui-mode
llm-router sharing off                 # ayrıca: status
llm-router backup export yedek.json    # dosya izni 0600; anahtarlar düz metin içerir
llm-router backup import yedek.json    # birleştirir; hepsinin yerine yazmak için --replace
llm-router tui                         # tam ekran metin arayüzü
llm-router help [komut]
```

Genel bayraklar komuttan önce ya da sonra verilir: `-config DOSYA`, `-data KLASÖR`, `--url ADRES`, `--lang tr|en`, `--json` (makine okur çıktı), `--yes` (onay sorma). Çıkış kodları: 0 tamam, 1 hata, 2 kullanım, 3 yönlendiriciye ulaşılamadı, 4 giriş başarısız.

**Giriş.** Yönlendiricinin çalıştığı makinede parola gerekmez (CLI ve Masaüstü + CLI paketleri; Masaüstü paketi jetonu hiç üretmez): sunucu başlarken `<veri klasörü>/cli.token` dosyasına rastgele bir jeton yazar (izin 0600, çıkışta silinir) ve komut satırı onunla giriş yapar. Olmazsa sırayla `LLM_ROUTER_ADMIN_PASSWORD` ortam değişkeni, sonra terminalde gizli parola istemi denenir. `--url` (başka bir yönetim adresi) jeton dosyasını hiç kullanmaz. Yönetim parolası henüz belirlenmediyse `llm-router password` ilk parolayı girişsiz belirler (jeton dosyası okunamasa bile mevcut parola sorulmaz); diğer komutlar parola sormak yerine bu komuta yönlendirir. Oturum `<veri klasörü>/cli-session.json` dosyasında (0600) önbelleğe alınır ve sessizce yenilenir. **`providers set-key` anahtarı asla argüman olarak almaz** (kabuk geçmişine ve süreç listesine düşerdi): ekosuz sorar ya da standart girdiden okur.

### Metin arayüzü (`llm-router tui`)

Basit panodaki canlı verinin aynısını gösteren tam ekran bir arayüzdür; terminal ve SSH oturumları içindir (80×24 ve üstü; pencere daha küçükse uyarı gösterir). Sunucunun olay akışını izler: tarayıcıdan eklenen bir anahtar ya da başka bir istemcinin kapattığı model, hiçbir tuşa basmadan görünür.

| Sekme | Ne yapar |
| --- | --- |
| 1 Pano | dikkat satırı, günlük grafik (`m` ile istek / token / hata) ve yanında 12 aylık grafik, sekiz sayı kutusu, bu ayın en çok kullanılan model / sağlayıcı / anahtarları, son istekler (`Enter` ayrıntıyı açar), durum şeridi |
| 2 Anahtarlar | oluştur (`n`, tam anahtar bir kez gösterilir), duraklat / sürdür (`Space`), göster (`g`), yenile (`x`), sil (`d`), master anahtar (`M`) |
| 3 Sağlayıcılar | aç / kapat (`Space`), anahtar gir (`k`, gizli giriş), anahtarı sil (`K`), bağlantı sına (`t`), model keşfi (`f`), model başına anahtarlar (`Space`), model ekle (`a`), gizle (`-`), modeli ücretsiz say (`z`) ve gizlenenler listesi (`H`: `u`/`Enter` geri getir, `x` kalıcı sil), ücretli abonelik etiketi (`p`), ücret türü (`b`), oturum başlığı (`o`), yeni modelleri kendiliğinden ekleme (`N`), beklemeyi kaldır (`c` seçili, `C` tümü) |
| 4 Yönlendirme | varsayılan kalite (`t`), özel yönlendirmeler (`n e d o`; `o` kipi değiştirir, Dengeli dahil), yalnız ücretsiz (`F`), adıyla çağrılan model için yedek (`f`), küçük işler yönlendirmesi (`b`), sıralı modeller (`Shift+↑/↓`, `a` ekle, `d` çıkar, `x` seçili modeli her yerden gizler). Düzenlemeler taslakta kalır: `s` kaydeder, `u` atar; sekmeden ya da uygulamadan çıkarken önce sorulur |
| 5 İstekler | canlı tablo, yalnız hatalar (`e`), süzgeç (`/`), denemeler ve sağlayıcının kendi hata metniyle ayrıntı |
| 6 Ayarlar | dil, varsayılan kalite, paylaşımı kapatma, yönetim parolasını değiştirme, yedek dışa/içe aktarma, sürüm / yollar / bu oturumun nasıl açıldığı |

Her yerde geçerli tuşlar: `1`–`6` / `Tab` sekme değiştirir, ok tuşları ya da `j k` gezer, `Enter` açar, `Esc` geri döner, `r` yeniler, `?` görünen sekmenin tuşlarını listeler, `q` ya da `Ctrl+C` çıkar. Fare de çalışır (sekmeye ya da satıra tıklayın, tekerlek kaydırır). Renkler ölçülüdür ve terminalinizin paletine uyar; `NO_COLOR` dikkate alınır. Limitler ve bütçeler, davet ve eşleştirmeler, ücretsiz sağlayıcı taraması, deneme alanı, model kontrolü ve gelişmiş kural tablosu tarayıcıda kalır.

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

### Otomatik kota takibi

Router, OpenRouter, Command Code, Z.ai, TokenRouter, Kilo, Claude (router makinesinde Claude Code girişi gerekir) ve Alibaba Token Plan (`bl` konsol girişi gerekir) için kalan kotayı ve ücretsiz model listesini 10 dakikada bir sorgular (ayarlanabilir, 0 = kapalı). Kotası biten model kapatılmaz: sıranın sonuna alınır, kota gelince yerine döner. Ücretsiz listesi yalnız eklediğiniz modellerin sınıfını belirler. Diğer sağlayıcılarda kota bittiği hata gelince anlaşılır. Genel bakış sayfasında, `llm-router quota` komutunda ve TUI'nin 7. sekmesinde görünür.

---

## Yedekleme: dışa ve içe aktarma

Yönetim → **Ayarlar → Yedekleme**, terminal arayüzü (**Ayarlar → Yedeği dışa /
içe aktar**) ya da `llm-router backup export|import`.

Uygulama hiçbir kişisel ayarla gelmez. Kendi sağlayıcı, yönlendirme ve
anahtarlarınızı kaynak klasörünün dışındaki bir yedek dosyasında saklayın ve
kurulumdan sonra içe aktarın.

- **Dışa aktar**: tek JSON dosyasında sağlayıcılar, modeller, yönlendirmeler,
  limitler, özellik bayrakları, sağlayıcı API anahtarları (**düz metin — dosyayı
  gizli tutun, depoya koymayın**) ve kişi anahtarları (yalnız SHA-256 özeti).
- **İçe aktar**: iki mod
  - **Birleştir (mevcutları koru)** — eşleşen sağlayıcı (limitleriyle), anahtar,
    model ve yönlendirmelerin üzerine yazılır, yenileri eklenir, gerisi kalır. Yeni
    kişiler limitleriyle eklenir; var olan kişilere dokunulmaz. Bütçe, kota
    kayıtları, özellik bayrakları ve genel ayarlar **alınmaz**.
  - **Tamamen değiştir** — yapılandırma dosyadaki hâle gelir (onay ister). Yeni
    kurulumda bunu kullanın.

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
llm-router --reset-admin       # yönetim parolasını sıfırla (terminalde yeni parolayı sorar)
llm-router --config <yol>      # farklı yapılandırma dosyası
llm-router --data <dizin>      # farklı veri dizini
llm-router <komut> ...         # çalışan yönlendiriciyi yönet (status, keys, tui, ...)
```

Komutlar ve metin arayüzü [Komut satırı ve metin arayüzü](#komut-satırı-ve-metin-arayüzü) bölümünde anlatılır.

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
./scripts/package.sh   # sürümlü paketler: 3 paket türü x 6 platform
./scripts/installers.sh  # bu paketlerden kurulum dosyaları: Windows setup.exe, .deb, .rpm, macOS .pkg
```

`installers.sh` için `makensis` (NSIS 3), `dpkg-deb`, `rpmbuild`, `xar`, `mkbom` (bomutils), `cpio` ve `llvm-lipo` gerekir; önce `PATH`'te, sonra `$TEKNO_PKG_TOOLS`'ta, sonra `~/.local/opt/tekno-pkg-tools/bin` altında aranır. `./scripts/installers.sh windows` (ya da `linux`, `macos`) yalnız bir hedefi üretir.

Paket türleri Go build etiketleridir. Etiketsiz varsayılan derleme **Masaüstü + CLI**'dır; `-tags nocli` **Masaüstü**'nü (komut satırı / metin arayüzü kodu bağlanmaz), `-tags noui` **CLI**'yı (tarayıcı varlıkları gömülmez) üretir. İki etiketi birlikte vermek bilerek derleme hatası verir.

```bash
go build ./cmd/llm-router                 # Masaüstü + CLI
go build -tags nocli ./cmd/llm-router     # Masaüstü
go build -tags noui ./cmd/llm-router      # CLI
```

Sürüm `VERSION` dosyasındadır; `./scripts/bump-version.sh` yama numarasını artırır.

---

## Paketler

Her yayın üç paket türüyle gelir (`<paket>` = `desktop-cli`, `desktop` ya da `cli`; bkz. [Paket seçimi](#paket-seçimi)): **Masaüstü + CLI** önerilen, **Masaüstü** yalnız tarayıcı, **CLI** yalnız terminal (tarayıcı arayüzü yok).

| Dosya | Platform |
|---|---|
| `tekno-llm-router-<v>-<paket>-windows-amd64.zip` | Windows 10/11 x64 |
| `tekno-llm-router-<v>-<paket>-windows-arm64.zip` | Windows ARM64 |
| `tekno-llm-router-<v>-<paket>-linux-amd64.tar.gz` | Linux x64 |
| `tekno-llm-router-<v>-<paket>-linux-arm64.tar.gz` | Linux ARM64 |
| `tekno-llm-router-<v>-<paket>-darwin-amd64.tar.gz` | macOS Intel |
| `tekno-llm-router-<v>-<paket>-darwin-arm64.tar.gz` | macOS Apple Silicon |
| `tekno-llm-router-<v>-<paket>-all-platforms.zip` | O paket türünün altı platformu (+ README, CHANGELOG) |
| `tekno-llm-router-<v>-source.tar.gz` | Kaynak |
| `tekno-llm-router-<v>-windows-setup.exe` | Windows kurulumu (x64 + ARM64, paket türü kurulumda seçilir) |
| `tekno-llm-router-<v>-macos.pkg` | macOS kurulumu (Intel + Apple Silicon, paket türü kurulumda seçilir) |
| `tekno-llm-router-<paket>_<v>_<arch>.deb` | Debian / Ubuntu paketi (amd64, arm64) |
| `tekno-llm-router-<paket>-<v>-1.<arch>.rpm` | Fedora / RHEL / openSUSE paketi (x86_64, aarch64) |
| `SHA256SUMS.txt` | Her arşivin ve kurulum dosyasının bütünlük özeti |

İkililer ve kurulum dosyaları imzasızdır; Windows SmartScreen ve macOS Gatekeeper uyarabilir.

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
adresinde normal bir sağlayıcıdır. Anahtar gerekmez; ama LM Studio kartı, başka
bir cihazdaki Magnitude gibi anahtar isteyen bir sunucuya bağlanıyorsanız isteğe
bağlı bir anahtar kutusu sunar (kayıtlıysa Bearer olarak gönderilir).

**Yeni makineye nasıl taşırım?** Paketi kurun, eski makinede **Ayarlar → Dışa
aktar**, yenisinde **İçe aktar**.

---

## Lisans

[LICENSE](LICENSE) dosyasına bakın. Kullanım riski size aittir; garanti yoktur.
Sağlayıcı şartları ve fiyatları sizin sorumluluğunuzdadır.
