# Değişiklik Günlüğü

## 4.8.0 — 2027-01-01

Ücretsiz bir model sonradan ücretli olursa para harcanmasın diye iki ayar. İkisi de varsayılan kapalı.

- Yönlendirme **Yalnız ücretsiz**: açıkken yalnız yerel ve ücretsiz modeller kullanılır; hiçbiri kalmazsa ücretliye düşülmez, hata döner. CLI: `routes free-only <ad> on|off`; terminal arayüzü: `F`.
- Sağlayıcı **Yeni modelleri kendiliğinden ekle**: kapatınca model denetimi ve otomatik keşif o sağlayıcıya model eklemez; elle keşif yine ekler. CLI: `providers auto-add <kimlik> on|off`; terminal arayüzü: `N`.
- Web arayüzü kaydetmeden önce güncel ayarı okur: komut satırından ya da terminal arayüzünden yapılan değişiklikler eski sayfayla ezilmez; yönlendirmeler başka yerde değiştiyse önce sorar.

## 4.7.0 — 2026-12-30

Yedek artık komut satırından ve terminal arayüzünden de içe alınabiliyor.

- Yeni: `llm-router backup import <dosya> [--replace]` ve terminal arayüzünde **Ayarlar → Yedeği içe aktar** / **Yedekten tamamen geri yükle**. Varsayılan birleştirir; `--replace` onay ister.
- Paketler artık derleyen makineye ait bilgi (sahip, makine adı, dosya yolu) taşımaz.
- README düzeltmesi: yedek dosyasında sağlayıcı anahtarları düz metindir.

## 4.6.2 — 2026-12-30

Genel bakıştaki sağlık listesi kısaltıldı.

- Web Genel bakış ekranındaki sağlık kartı ve `llm-router status` artık yalnız sorunlu kayıtların (hata vermiş ya da beklemedeki modeller) en yeni 10'unu, yeniden eskiye gösterir. Daha fazlası varsa başlıkta "(10/N)" yazar.
- Ayarlar ekranındaki sağlık kartı, `status --json` ve `status parked` tam listeyi göstermeye devam eder.
- Sağlık API'si her kayıtta `updated_at` alanını da döndürür. `config.json` ya da veritabanı değişikliği yok.

## 4.6.1 — 2026-12-25

Alibaba Token Plan konsol giriş komutu düzeltildi.

- Yeni Bailian CLI (`bl` 2.27.1) tarayıcı girişinde `--console-region` kabul etmiyor; router'ın gösterdiği komut hata veriyordu. Uluslararası hesap için artık `bl auth login --oauth --console-site international` gösterilir. Çin bölgelerinde komut aynı.
- Terminal arayüzünde (TUI) giriş komutu dar ekranda tireden bölünüyordu; artık kendi satırında bütün görünür.
- `--oauth` eski `bl` sürümlerinde (ör. 2.14.0) yok; komut tanınmazsa önce `bl`'yi güncelleyin.
- Başka davranış ya da `config.json` değişikliği yok.

## 4.6.0 — 2026-12-25

Otomatik kota takibi: router desteklenen sağlayıcıların kalan kotasını ve ücretsiz model listesini düzenli olarak sorgular, ekranda gösterir ve sırayı buna göre ayarlar.

- **Sorgulananlar:** OpenRouter, Command Code, Z.ai, TokenRouter, Kilo, Claude (o makinede Claude Code girişi gerekir), Alibaba Token Plan (`bl` konsol girişi gerekir). Diğerlerinde (ör. Google, Groq) kota bittiği ancak sağlayıcı hata verince anlaşılır.
- **Sıraya etkisi:** kotası biten model kapatılmaz ve elenmez, sıranın sonuna alınır; kota gelince yerine döner. Azalan kota dengeli kipte kendi sınıfının sonuna geçer. Bilinmeyen ya da eski bilgi hiçbir şeyi değiştirmez.
- **Ücretsiz modeller:** sorgulanan ücretsiz listesi, router'da zaten ekli modellerin sınıfını belirler. Yeni çıkan ücretsiz modeller kendiliğinden eklenmez.
- **Web:** Genel bakışta kota satırları (kalan, yenilenme, bakiye), "Yenile", denetim aralığı.
- **CLI / TUI:** `llm-router quota [--refresh] [--json]`, `llm-router quota interval <dakika|0>`; TUI'de 7. sekme (`r` yeniler).
- **Yönetim API:** `GET /admin/api/quotas[?refresh=1]`, `PUT /admin/api/quotas/settings`.
- **Ayar:** denetim aralığı varsayılan 10 dakika (0 = kapalı, 5–1440). `config.json` biçimi değişmedi; 4.5.2'ye dönülebilir.
- Eksi bakiye `-$0.42` biçiminde yazılır.
- **Testler:** yeni birim testleri ve bağımsız test ajanı denetimi. Sağlayıcı yanıtları sahte veriyle sınandı; **gerçek anahtarla doğrulanmadı** — kurduktan sonra bakiyeleri gerçek hesaplarla karşılaştırın.

## 4.5.2 — 2026-12-24

- **Bağlamı bilinmeyen modeller artık elenmiyor:** sağlayıcı bağlam boyutunu bildirmiyorsa router 32K uydurmuyor, "bilinmiyor" (0) yazıyor. Eskiden otomatik bulunan ya da elle eklenen ve 32768 kalmış kayıtlar ilk açılışta düzelir; sonradan yazdığınız 32768 korunur.
- **Bağlam değeri değiştirilebiliyor:** web (Gelişmiş kip → Yönlendirme → "Gelişmiş: eski 5×3 tablo ve model bilgileri" → Bağlam → "Model tablosunu kaydet"), CLI `llm-router models context <model> <sayı | 0>`, TUI Sağlayıcılar ekranında model listesinde `w`.
- **`reasoning_effort` reddi:** model bu alanı 400 ile reddederse aynı model alan olmadan bir kez yeniden denenir.
- **503 mesajı kısa nedeni yazıyor** (yalnız sayılar: kapalı, bağlam aşıldı, beklemede vb.). Tam liste istek kaydında (yönetim ekranı); kişi anahtarıyla bakılan `/v1/usage/me` artık hata ayrıntısı döndürmüyor. Yönlendirme önerisi de bağlamı bilinmeyen modeli elemiyor.
- **Bağlantı testi ücretsiz modeli seçiyor:** kredisi bitmiş sağlayıcı (ör. Kilo) paralı model denendiği için artık açılamaz kalmıyor. Açık model varken kapalı ya da gizli model sınamada kullanılmıyor.
- Not: yapılandırma sürümü 3 oldu. 4.5.1'e geri dönülecekse güncellemeden önce alınan `config.json` yedeği de geri konmalıdır.

## 4.5.1 — 2026-12-23

- **Modele "ücretsiz" işareti:** kredili ya da abonelikli sağlayıcıdaki ücretsiz modeller (ör. z.ai `glm-4.7-flash`) tek tek ücretsiz sayılabilir; dengeli kipte ücretsizlerle birlikte öne alınır. Web: yönlendirme sayfasında modelin yanındaki `$0` düğmesi. CLI: `models free|unfree <model>`. TUI: Sağlayıcılar → model listesi → `z`. Yerel modellerde etkisi yoktur.
- Not: işaret kullanıldıktan sonra 4.5.0'a geri dönülürse eski sürüm yapılandırmadaki `free` alanını tanımaz ve açılmaz; dönmeden önce işaretleri kaldırın.

## 4.5.0 — 2026-12-23

Kota farkındalığı: router artık hangi sağlayıcının bittiğini anlıyor, onu sıfırlanana kadar bekletiyor ve işleri önce ücretsiz, sonra en ucuz sağlayıcıya dağıtıyor. Her şey web, CLI ve TUI'de birlikte.

- **Bekletme:** "Kota doldu", "kredi bitti", "şu saatte sıfırlanır" yanıtları tanınır; model (ya da hesap geneliyse o sağlayıcının tüm modelleri) o saate kadar denenmez. Saat yanıttan okunur (zaman damgası ve UTC farkı, "retry in 2 hours 30 minutes", `Retry-After`); yoksa hesap geneli hatada en az 1 saat, hız sınırında en çok 15 dakika, hiçbir zaman 6 saatten uzun ya da 60 saniyeden kısa değil. Akışta 200 + JSON hata gövdesi de yakalanır. Bekleme yeniden başlatmada korunur.
- **Ücret türü:** Her sağlayıcıya "ücretsiz / abonelik / kredili" türü verilir (boş = otomatik). Kredili sağlayıcıdaki fiyatı bilinmeyen modeller artık "ücretsiz" değil "kredili (fiyat bilinmiyor)" görünür; adı `:free`, `/free`, `-free` ile biten sıfır fiyatlı modeller ücretsiz sayılır.
- **Dengeli kip:** Yönlendirmelerde yeni kip. Sıra: ücretsiz → abonelik → yerel model → yüklü kredi. Ücretsizlerde bugün en az kullanılan, abonelik ve kredide en ucuz öne geçer; fiyatı bilinmeyen sona kalır. Aynı konuşma, daha iyi bir sınıf açılmadıkça aynı sağlayıcıda kalır.
- **Adıyla çağrılan model:** İstek bir modeli adıyla seçse bile o model beklemedeyse, kapalıysa ya da hata verirse seçilen yedek yönlendirmeye geçilir (yanıtta uyarı satırı).
- **Küçük işler:** Özet, başlık, çeviri, sınıflandırma gibi kısa arka plan işleri ayrı bir yönlendirmeye gönderilebilir. Yalnız sistem iletisi ve son kullanıcı iletisinin ilk/son 300 karakteri taranır; kod içindeki `summarize(` gibi adlar sayılmaz.
- **Oturum başlığı:** Sağlayıcıya konuşma kimliği başlığı (`session_header`) eklenebilir; Command Code için kendiliğinden gönderilir.
- **Web:** Sağlayıcı kartında "Ücret türü" ve "Oturum başlığı", "Beklemede" rozetleri; Yönlendirme'de "Dengeli" kipi ve iki seçim kutusu; Genel bakış ve Ayarlar'da sağlık kartında "Beklemeyi kaldır" / "Tüm beklemeleri kaldır".
- **CLI:** `providers billing`, `providers session-header`, `routes mode`, `routes fallback`, `routes background`, `status parked`, `status unpark`. TUI: Sağlayıcılar `b` `o` `c` `C`, Yönlendirme `f` `b`.
- **Yönetim API:** `DELETE /admin/api/health[?model=<id>]`; olmayan bir yönlendirmeye verilen yedek/küçük iş ataması kaydetmede 400 döner; birleştirerek içe aktarmada sessizce atlanır ve var olan atamalar korunur.
- **Testler:** Yeni birim ve uçtan uca testler (bekletme, dengeli sıra, yapışkanlık, içe aktarma, CLI/TUI). Bağımsız test ajanı gerçek ikili ve sahte sağlayıcıyla sınadı; bulduğu sorunlar düzeltilip yeniden sınandı.
- **Mevcut kurulumlar:** Yeni alanlar boşken davranış 4.4.1 ile aynıdır; hiçbir yönlendirme kendiliğinden "Dengeli" olmaz. **Geri dönüş uyarısı:** yeni alanları içeren bir yapılandırmayı 4.4.1 yükleyemez; geri dönmeden önce alanları boşaltın ya da yedekten dönün.
- **Bilinen sınırlar:** Her 402 yanıtı o sağlayıcıyı süresi dolana ya da bekleme kaldırılana kadar bekletir. Her şey beklemedeyken dönen 503'te `Retry-After` yoktur. `random` / `round_robin` kiplerinde akışın ilk olayında gelen kota hatası bekletilmez. Adı tam olarak `none` olan yönlendirme yedek olarak atanamaz. UTC dışındaki adlı saat dilimleri UTC sayılır.

## 4.4.1 — 2026-12-23

İlk parola CLI'den belirlenirken "mevcut parola" sorulması düzeltildi. CLI yeniden yazıldı sayılmaz; yalnız giriş sırası ve `password` komutu değişti.

- **Hata:** CLI, yerel jeton dosyasını (`<veri klasörü>/cli.token`) okuyamayınca (örn. başka veri klasörüne bakınca) parola henüz yokken bile "Yönetim parolası" soruyordu; sonra "`llm-router password` çalıştırın" diyerek kendi komutuna geri yolluyordu.
- **`llm-router password`:** Parola yoksa giriş yapmadan yalnız "yeni parola + tekrar" ister (kurulum ucu `GET/POST /admin/api/setup` girişsiz çalışır). Parola varsa akış aynı: giriş, mevcut parola, yenisi.
- **Diğer komutlar:** Parola yokken ve jeton okunamıyorsa (`status`, `tui`, `keys` …) parola sormaz; çıkış kodu 4 ile "`llm-router password` çalıştırın" der. Eski sunucuda (kurulum ucu yok) giriş sırası değişmez.
- **Testler:** `internal/e2e/cli_test.go` — jetonsuz ilk kurulum, parola yokken parola istememe, eski sunucu taklidi. Bağımsız test ajanı 6 senaryoyu gerçek ikiliyle geçirdi.
- **Not:** Parola varken ve jeton okunamıyorken `password` komutu aynı parolayı iki kez sorar (önce giriş, sonra "mevcut parola"); eski davranış, değiştirilmedi.

## 4.4.0 — 2026-12-23

Yönetim parolası artık her kurulumda rastgele üretilip gösterilmiyor; ilk kurulumda kullanıcıdan isteniyor. Her şey web, CLI ve TUI'de birlikte.

- **İlk kurulum (web):** Parola belirlenmemişse giriş yerine "Yönetim parolasını belirleyin" ekranı gelir (en az 6 karakter, iki kez). Belirleyince doğrudan içeri girilir. Sunucu: `GET/POST /admin/api/setup`; yalnız parola yokken çalışır (varsa 409), tek yazar kazanır (eşzamanlı 8 istekte 1 başarılı), yalnız loopback yönetim dinleyicisinden erişilir.
- **İlk kurulum (CLI/TUI):** `llm-router password` ilk parolayı yalnız "yeni + tekrar" ile belirler; `llm-router tui` parola yoksa açılışta parola belirleme formunu gösterir. Aynı makinede jetonla parolasız giriş aynen çalışır.
- **Ayarlar:** Web'de (basit ve gelişmiş kip) "Parola değiştir" kartı, TUI Ayarlar'da satır ("belirle" → kurulumdan sonra "değiştir"), CLI'de `llm-router password`.
- **`--reset-admin`:** Parola üretmez; terminalde yeni parolayı gizli iki kez sorar. Terminal yoksa `LLM_ROUTER_ADMIN_PASSWORD` (en az 6 karakter) kullanılır, o da yoksa hata verir ve eski parola kalır. Açık yönetim oturumları kapanır. "Yönetim parolasını sıfırla" kısayolları (Windows `.bat`, Linux/macOS) bu soruyu açılan pencerede gösterir.
- **Açılış çıktısı:** Parola kutusu kalktı; parola yoksa "Yönetim parolası henüz belirlenmedi" satırı çıkar. `LLM_ROUTER_ADMIN_PASSWORD` (≥6) verilirse ilk açılışta parola o olur, kurulum ekranı çıkmaz.
- **Mevcut kurulumlar:** Parolası olan kurulumlar aynen devam eder; kurulum ekranı yalnız taze veride çıkar. 4.3.0 verisiyle yükseltme denendi.
- **Metinler:** README, SECURITY, kurulum sihirbazı ve paket içindeki OKU-BENI/FIRST-RUN yazıları "parola bir kez gösterilir" yerine "ilk açılışta siz belirlersiniz" der.
- **Dikkat:** En az parola uzunluğu 6 karakterdir (parola değiştirmede de; önceki sürümlerde değiştirirken 12 isteniyordu). Parola belirlenmeden önce aynı makinedeki başka bir kullanıcı sizden önce davranırsa parolayı o belirler; kurulumdan sonra tarayıcıyı hemen açın. Parola politikası yalnız uzunluktur. Kurulum sihirbazlarına (exe, deb, rpm, pkg) parola sayfası eklenmedi.
- **Bilinen küçük noktalar:** Kurulum ekranında dil seçici yok (TR açılır). 5 yanlış denemeden sonra yaklaşık 15 dakika kilit vardır.

## 4.3.0 — 2026-12-22

Bundan sonra her özellik hem tarayıcı arayüzüne hem komut satırı / metin arayüzüne birlikte eklenir. Bu sürüm 4.2.3–4.2.5'teki model yönetimini CLI ve TUI'ye taşır.

- **CLI:** `models add <sağlayıcı> <model> [--name AD]` (listede çıkmayan modeli elle ekler), `models hide|unhide|remove <model>` (`remove` onay ister, `--yes` atlar), `providers subscription <kimlik> on|off` (ücretli abonelik etiketi). `providers list`'e PLAN sütunu eklendi. `models list` gizli modelleri artık göstermez; `--hidden` yalnız gizlileri, `--all` hepsini gösterir. Gizli modelde `models enable` hata verir ve `models unhide` önerir. Claude Code köprüsünün aboneliği kapatılamaz.
- **TUI, Sağlayıcılar:** model bölmesinde `a` model ekler, `-` gizler, `H` Gizlenenler görünümünü açar (`u`/`Enter` geri getirir, `x` kalıcı siler); sol bölmede `a` model ekler, `p` abonelik etiketini değiştirir, `H` Gizlenenler'i açar. Gizli modeli olmayan sağlayıcıya geçince görünüm kapanır; bütün modeller gizliyse boş liste bunu söyler. Kaydedilmemiş yönlendirme taslağı varken gizleme reddedilir.
- **TUI, Yönlendirme:** `x` seçili modeli onaydan sonra bütün yönlendirmelerden ve kural zincirlerinden çıkarıp gizler.
- **TUI, dar terminal:** 80×24'te Sağlayıcılar ipucu satırı `a`, `p`, `H` tuşlarını düşürmez; plan bilgisi ayrı satırda.
- **Sunucu (web için de geçerli):** `PUT /admin/api/routing` gizli bir model içeren yönlendirmeyi 409 ile reddeder. Başka bir pencerede açık kalmış eski taslak, gizlediğiniz modeli yönlendirmelere geri koyamaz.
- **Dikkat:** Model gizlenmişse (`hidden` alanı) 4.2.4 ve öncesi sürümler yapılandırmayı yüklemez; hiç model gizlenmezse bir şey değişmez. Geri getirilen model yönlendirmenin sonuna eklenir; eski kural zincirleri geri yüklenmez.
- **Sınırlar:** `models list --json` süzgeçleri (`--hidden`, `--all`, `--provider`) uygulamaz, tüm modelleri `hidden` alanıyla döker. `models add` şablon sağlayıcılarda (`custom-openai`, `custom-anthropic`) ham bir hata verir.

## 4.2.5 — 2026-12-22

- **− düğmesi artık gizler (geri alınabilir):** Yönlendirme tablosundaki **−** modeli sağlayıcı listesinden silmez; **gizler ve kullanıma kapatır** (`Enabled=false`, yeni `hidden` alanı). Model bütün yönlendirmelerden ve kural zincirlerinden çıkar, katalogda kalır. "Modelleri getir" ve otomatik keşif gizli modeli açmaz ya da yeniden eklemez. Onay penceresi yok, çünkü geri alınabilir.
- **Gizlenenler (N) bölümü:** Her sağlayıcının altında katlanır bölüm. **Geri getir** modeli açar ve gizlenirken çıkarıldığı yönlendirmelere geri koyar (yönlendirmenin sonuna eklenir). **Kalıcı sil** 4.2.4'teki tam silmedir (geri gelmez, **Elle ekle** ile eklenir); Claude Code köprüsü modellerinde pasif.
- **Taslak:** Kaydedilmemiş yönlendirme taslağı varken gizleyip geri getirmek modeli taslağa da geri koyar. Gelişmiş model tablosunda gizli modeli açmak gizlilikten çıkarır (yönlendirmelere dönmez).
- **Claude Code köprüsü:** Köprü modelleri artık gizlenebilir; köprü yeniden açılışta bunları ekleyip açık yapmaz.
- **Dikkat (eski sürüme dönüş):** `hidden` içeren bir yapılandırmayı 4.2.4 ve öncesi sürümler yüklemez (bilinmeyen alan). Hiç model gizlenmezse alan yazılmaz ve hiçbir şey değişmez.
- **Sınırlar:** Eski kural tablosundaki (görev × kademe) birincil ve yedek seçimleri geri yüklenmez; yönlendirme kaydı son 300 gizlenen modelle sınırlı. Komut satırı ve metin arayüzünde gizleme yok. "Gizli model keşifte açılmıyor" davranışı sahte `/v1/models` sunucusuyla Go testinde kanıtlandı; gerçek bir sağlayıcıyla denenmedi.

## 4.2.4 — 2026-12-22

- **Modeli listeden tamamen silme (−):** Yönlendirme tablosu sayfasında, sağdaki sağlayıcı-model listesinde her modelin **+** düğmesinin yanında yeni **−** düğmesi var. Basınca (onaydan sonra) model sağlayıcının model listesinden tamamen silinir; bütün isimli yönlendirmelerden ve kural zincirlerinden de çıkar. Kaydet gerekmez, silme sunucuda hemen uygulanır.
- **Geri gelmez:** Silinen modeller yapılandırmada `removed_models` altında (sağlayıcı kimliği → upstream kimlikleri) tutulur; "Modelleri getir" ve otomatik keşif bunları geri eklemez. Geri getirmek için **Elle ekle** kullanılır, model listeden çıkar. Sağlayıcı silinirse onun listesi de gider.
- **Kurallar:** Claude Code köprüsünün modelleri silinemez (köprü her açılışta ekler). Bir kural (görev × kademe) yalnız o modeli birincil olarak kullanıyor ve yedeği yoksa silme reddedilir (409, "önce kuralı değiştirin"); yedeği varsa birincil yedeğe geçer. İzin ve engel listeleri (`allow/deny`) güncellenmez.
- **Arayüz:** Kaydedilmemiş yönlendirme taslağında silinen model varsa taslaktan da çıkar. Sağdaki liste 1024 px genişlikte yatay kayıyor, **+** düğmesi kesiliyordu; sütun genişliği sınırlandı.
- **Dikkat (eski sürüme dönüş):** `removed_models` içeren bir yapılandırmayı 4.2.3 ve öncesi sürümler yüklemez (bilinmeyen alan). Hiç model silinmezse alan yazılmaz ve hiçbir şey değişmez.
- **Sınırlar:** Komut satırı ve metin arayüzünde silme yok. "Silinen geri gelmiyor" davranışı sahte `/v1/models` sunucusuyla Go testinde kanıtlandı; gerçek bir sağlayıcıyla denenmedi.

## 4.2.3 — 2026-12-16

- **Elle model ekleme:** Yönlendirme tablosu sayfasında, sağlayıcı listesinde her sağlayıcının altında model kimliği (ör. `gpt-5-mini`) ve isteğe bağlı görünen ad kutusu ile **Elle ekle** düğmesi var (Enter da ekler). Sağlayıcının model listesinde çıkmayan ya da `/models` adresi olmayan sunucuların modelleri bu yolla kataloğa girer ve yönlendirmeye **+** ile eklenir. Kayıt keşfedilen modellerle aynı biçimde oluşur (yetenek, kalite ve hız model adından tahmin edilir; fiyat boş). Aynı model ikinci kez eklenemez, kimlikte boşluk olamaz (en çok 200 karakter), Claude Code köprüsüne model eklenemez. Yeni uç: `POST /admin/api/providers/{id}/models`.
- **Ücretli abonelik etiketi:** Sağlayıcı kartında yeni **Ücretli abonelik** kutusu var (sabit ücretli coding plan, token planı gibi). İşaretli sağlayıcının adının yanında ve modellerinde fiyatı 0 olduğu için görünen "ücretsiz" etiketi yerine **ücretli abonelik** yazar. Claude Code köprüsü yapısı gereği her zaman abonelik sayılır. Eski kayıtlar işaretsiz gelir: abonelik sağlayıcılarda kutuyu bir kez işaretleyip kaydedin. LM Studio modelleri artık "abonelik" değil, yerel oldukları için "ücretsiz" görünür.
- **Sınırlar:** Elle eklenen modelin fiyatı 0 kalır (keşfedilenlerle aynı). Komut satırı ve metin arayüzünde elle ekleme ve abonelik kutusu yok. Gerçek bir sağlayıcıya istek gönderilmedi; yalnız katalog ve arayüz denendi.

## 4.2.2 — 2026-12-16

- **LM Studio kartında isteğe bağlı anahtar:** LM Studio sağlayıcısı anahtarsızdı ve kartta anahtar kutusu yoktu; ağdaki bir Magnitude (başka cihazlardan Bearer anahtarı ister) "HTTP 401 … A Magnitude API key is required from other devices" döndürüyordu ve model eklenemiyordu. Artık yalnız `lmstudio` türündeki kartta isteğe bağlı anahtar kutusu var; kayıtlıysa bağlantı sınaması, model keşfi ve istekler `Authorization: Bearer` gönderir. Claude Code köprüsü gibi diğer anahtarsız sağlayıcılara anahtar gitmez. CLI (`providers` tablosu) ve metin arayüzü (`k` tuşu) aynı davranır.
- **401/403 hatasında anahtar ipucu:** bağlantı sınaması 401 ya da 403 alırsa hata gönderilen anahtarın uzunluğunu ve son dört karakterini de yazar ("gönderilen anahtar: 33 karakter, sonu …xxxx"). Eksik yapıştırılmış anahtar (ör. Z.AI `kimlik.gizli` anahtarının yalnız kimlik kısmı, çift tıklayarak kopyalayınca olur) hemen anlaşılır. Anahtarın kendisi hiçbir yerde yazılmaz.
- **Sınırlar:** Magnitude'a gerçek ağ üzerinden bağlanılmadı (sahte sunucuyla denendi); "Etkin olmuyor" şikâyeti ayrı bir ret olarak yeniden üretilemedi, büyük olasılıkla 401 yüzünden hiç model gelmediği içindi. Kurulum dosyaları imzasızdır.

## 4.2.1 — 2026-12-16

- **Sürüm numaralı adresler:** `/v4` (Z.AI), `/v3` (Volcengine) gibi sürümü adreste taşıyan sağlayıcılara router fazladan `/v1` ekliyordu (`…/v4/v1/chat/completions`); bağlantı testi ve istekler bu yüzden "HTTP 401 token expired or incorrect" gibi hatalarla bozuluyordu. Adres `v1`, `v3`, `v4`, `v1beta` gibi bir sürümle bitiyorsa artık ikinci bir `/v1` eklenmez; `/v1` eklenen adresler aynen kaldı. `/v1beta` adresinde model listesi de doğru yola gider.
- **Windows otomatik başlatma:** kurulumda yeni **Windows açılınca arka planda otomatik başlat** kutusu (varsayılan açık) `HKCU\…\Run` altına pencere ve tarayıcı açmayan bir başlatma kaydı yazar. Kurulum, çalışan router'ı yükseltme için durdurduysa ya da kutu açıksa bitişte sunucuyu hemen başlatır; sessiz kurulumda `/AUTOSTART=0` kaydı kapatır. Kaldırıcı kaydı siler. Önceden yeniden kurulumdan sonra router kendiliğinden açılmıyordu.
- **Sınırlar:** Windows oturum açılışında başlama gerçek Windows'ta denenmedi (Wine'da kurma, yeniden kurma, kaldırma denendi); gerçek Z.AI'ye anahtarla istek atılmadı, yalnız adres oluşturma test edildi. Kurulum dosyası imzasızdır.

## 4.2.0 — 2026-12-14

- **Ses, video ve PDF yetenekleri:** modellere `audio`, `video` ve `pdf` yetenekleri eklendi (görsel için `vision` zaten vardı). Router bu parçaları OpenAI (`input_audio`, `video_url`, `file`), Anthropic (`document`), Responses (`input_file`) ve Gemini (`inlineData`/`fileData`, MIME türüne göre) isteklerinde tanır; Gemini ses ve videosu artık "görsel" sayılmaz. Bu parçaları içeren istek yalnız ilgili yeteneği olan modellere gider; uygun model yoksa `503 no_route` döner ve elenme nedeni mesajda yazar (`yetenek uyumsuz (audio gerekli)`). Elle seçilen modelde de neden görünür.
- **Düşen parça uyarısı:** istek ile sağlayıcı farklı biçimdeyse ses, video ve PDF çeviride taşınamaz ve gövdeden çıkar; bu artık sessiz değil, yanıt başlığındaki uyarıda (`X-LLM-Warning-B64`) yazar. Aynı biçimde parçalar olduğu gibi geçer.
- **Keşfedilen modellere görsel yeteneği:** sağlayıcıdan keşfedilen modeller yalnız metin ve araç yeteneği alıyordu; yerel bir görsel model (ör. Qwen-VL) görselli istekte "yetenek uyumsuz" diye eleniyordu. Yetenekler artık model adından tahmin edilir (`vl`, `vision`, `llava`, `pixtral`, `omni`, `gemini`, `claude`, `gpt-4o/5/6`...); konuşma üreten (TTS) modeller ses girdisi sayılmaz, Claude Code köprüsü modellerine hiçbir şey eklenmez.
- **Yapılandırma sürümü 2:** açılışta eski (sürüm 1) yapılandırmadaki tüm modellere tahmini yetenekler bir kez eklenir ve kalıcılaşır; sonradan elle kaldırılan yetenek geri gelmez. Yeni varsayılan katalogda Gemini modelleri ses, video ve PDF; Claude ve GPT modelleri PDF yeteneği taşır.
- **Arayüz:** Yönlendirme tablosu → "Gelişmiş: eski 5×3 tablo ve model bilgileri" bölümündeki model tablosuna düzenlenebilir **Yetenekler** sütunu eklendi (virgülle: `text, tools, thinking, caching, vision, audio, video, pdf`). Tahmin yanlışsa buradan düzeltilir.
- **Sınırlar:** gerçek sağlayıcılara ses, video ya da PDF gönderilerek denenmedi; ad tahmini bir sezgidir. İstek ve sağlayıcı biçimi farklıysa ses, video ve PDF yine düşer (yalnız uyarı çıkar).

## 4.1.2 — 2026-12-14

- **Windows: pencere açmadan arka planda çalışma.** Tarayıcılı paket türlerinde (`desktop`, `desktop-cli`) `Tekno LLM Router.bat` yerine `Tekno LLM Router.exe` gelir: sunucuyu görünür ya da simge durumunda bir konsol açmadan başlatır ve tarayıcıyı açar (yeni `cmd/llm-router-launch`, pencere alt sistemli). Başlat menüsü kısayolu ve kurulum sonu "başlat" seçeneği bunu kullanır. Metin arayüzü `.bat`'ları (`cli`, `desktop-cli`) sunucuyu artık aynı başlatıcıyla gizli başlatır; metin arayüzü konsolu görünür kalır. Sunucu günlüğü `data\llm-router.log` dosyasına yazılır (stderr; 5 MB üstünde sıfırlanır). **Dikkat:** ilk yönetim parolası stdout'a basıldığı için gizli çalışırken görünmez ve diske de yazılmaz; yeni parola için `Yonetim parolasini sifirla.bat` / Başlat menüsündeki sıfırlama kısayolu kullanılır. Yönetim adresi başlatıcıda 127.0.0.1:8788 olarak sabit (eski `.bat` ile aynı).

## 4.1.1 — 2026-12-12

- **Düzeltme — sağlayıcı anahtarı sınamadan önce kaydedilir:** Gelişmiş kipte sağlayıcı kartında anahtar kutuya yazılıp "Anahtarı kaydet"e basılmadan "Bağlantıyı test et", "Etkin" ya da "Kaydet"e basılınca sınama anahtarsız gidiyordu; anahtar isteyen sunucular (örneğin ağdaki başka bir makinede çalışan Magnitude: `http://<adres>:10100/inference/v1`) 401 döndürüyor, sağlayıcı eklenemiyordu. Artık üç düğme de kutudaki anahtarı önce kaydeder, sonra sınar; kutu yalnız işlem başarıyla bitince boşalır.

## 4.1.0 — 2026-12-11

- **Kurulum dosyaları:** Windows için tek `tekno-llm-router-<v>-windows-setup.exe` (x64 + ARM64; paket türü kurulumda seçilir; yalnız geçerli kullanıcıya, yönetici izni istemeden `%LOCALAPPDATA%\Programs\TeknoLLMRouter`; Başlat menüsü kısayolları, kaldırıcı, CLI içeren türlerde kullanıcı PATH'i; sessiz kurulum `/S /EDITION=…`), macOS için tek `tekno-llm-router-<v>-macos.pkg` (Intel + Apple Silicon, paket türü "Özelleştir" adımında seçilir, macOS 13+), Linux için her paket türüne ayrı `.deb` ve `.rpm` (amd64/arm64; birbirinin yerine geçer). Kaldırma ayarları ve verileri silmez. Kurulum dosyaları imzasızdır (SmartScreen / Gatekeeper uyarır).
- **Yönetim parolasını sıfırla kısayolu:** tarayıcı içeren paket türlerinde (arşivlerde `Yonetim parolasini sifirla.bat` / `Tekno LLM Router - Parola sifirla.sh`, Windows Başlat menüsü, Linux uygulama menüsü, macOS'ta `Tekno LLM Router Reset Password.app`). Kısayollar sunucuyu arka planda başlattığı için ilk açılışta yazılan parola görünmüyordu; sıfırlama çalışan sunucuda da hemen geçerli olur. Giriş ekranına bunu anlatan bir satır eklendi.
- **Paketleme:** `scripts/installers.sh` (Windows / Linux / macOS kurulumlarını `dist/` içindeki arşivlerden üretir, `SHA256SUMS.txt`'yi kurulum dosyalarıyla birlikte yeniden yazar), `scripts/installer-{windows,linux,macos}.sh`, `packaging/{windows,linux,macos}/`.

## 4.0.0 — 2026-12-11

- **Üç paket türü (edition):** her yayın artık **Masaüstü + CLI** (`desktop-cli`, önerilen: sunucu + tarayıcı arayüzü + komut satırı/TUI), **Masaüstü** (`desktop`: sunucu + tarayıcı arayüzü, CLI/TUI kodu bağlanmaz) ve **CLI** (`cli`: sunucu + komut satırı/TUI, tarayıcı arayüzü gömülü değil) olarak üç ayrı pakettir. Go build etiketleriyle derlenir: etiketsiz varsayılan derleme tam paketle aynıdır, `-tags nocli` Masaüstü, `-tags noui` CLI; ikisi birlikte bilerek derleme hatası verir (`internal/edition`). Masaüstü'nde `llm-router <komut>` tek satır açıklama yazıp 2 ile çıkar ve sunucu `cli.token` üretmez; CLI'da `GET /` düz metin açıklama verir, varlık yolları 404 olur, `/admin/api/*` aynen çalışır. `GET /admin/api/me` artık `edition` döndürür; paket türü sunucu açılış başlığında, `llm-router status` ve `help` çıktısında ve TUI Ayarlar → Hakkında'da görünür (`--version` yalın sürüm numarası olarak kalır; eski sunucu `edition` göndermezse satır yazılmaz). CLI paketinde açılış başlığı/parola kutusu tarayıcı yerine `llm-router tui`'yi gösterir ve ilk açılış onayı `llm-router api PUT settings --data '{"consent":true}'` ile verilir; TUI'deki "tarayıcıya git" ipuçları CLI paketinde buna göre değişir.
- **Paketleme (`scripts/package.sh`):** her platform için üç paket türü derlenir: `tekno-llm-router-<v>-<desktop|cli|desktop-cli>-<os>-<arch>.zip|.tar.gz` (üst klasör aynı adı taşır) ve her paket türü için `tekno-llm-router-<v>-<paket>-all-platforms.zip`; kaynak arşivi tek, `SHA256SUMS.txt` hepsini kapsar. Başlatıcılar paket türüne göre: Masaüstü = sunucu + tarayıcı; CLI = sunucuyu (çalışmıyorsa) başlatıp aynı terminalde TUI açar (Windows `.bat`, Unix `.sh`, Linux `.desktop` `Terminal=true`; tarayıcı açılmaz); Masaüstü + CLI = tarayıcı başlatıcıları + ek "Terminal" başlatıcısı. `OKU-BENI.txt` ve `FIRST-RUN.txt` paket türüne göre; paketlere `EDITION` dosyası girer ve `install.sh`/`install.ps1` son iletilerini buna göre yazar, `install.sh` Linux kısayolunun bütün `llm-router` çağrılarını kurulu yola çevirir.
- **Komut satırı** (`llm-router <komut>`): çalışan yönlendiriciyi terminalden yönetir; yalnız yönetim API'sini kullanır (`router.db`/`config.json`'a dokunmaz), tarayıcıyla aynı arka ucu denetler. Komutlar: `status`, `usage` (günlük/aylık çubuk grafik, bu ayın en çok kullanılanları), `keys` (list add pause resume delete show reset master), `providers` (list test enable disable set-key delete-key discover), `models`, `routes`, `requests` (+ `show`), `settings`, `sharing`, `backup export`, `password`, `login`/`logout`, `api` (ham çağrı), `tui`, `help`. Genel bayraklar: `-config`, `-data`, `--url`, `--lang tr|en`, `--json`, `--yes`; çıkış kodları 0 tamam, 1 hata, 2 kullanım, 3 ulaşılamadı, 4 giriş başarısız. Komutsuz `llm-router` eskisi gibi sunucuyu başlatır.
- **Parolasız yerel giriş:** sunucu dinleyicileri açtıktan sonra `<veri klasörü>/cli.token` dosyasına rastgele 256 bitlik bir jeton yazar (0600, çıkışta silinir); `POST /admin/api/login` artık `{"local_token": ...}` da kabul eder. Komut satırı önce bunu dener (yerel makinede parola sorulmaz), sonra `LLM_ROUTER_ADMIN_PASSWORD`, sonra terminalde gizli parola istemi. Yanlış jeton giriş sınırlayıcısını saymaz; `--url` ile verilen başka adreste jeton dosyası kullanılmaz. Oturum `cli-session.json` dosyasında (0600) önbelleğe alınır ve 401'de sessizce yenilenir. `providers set-key` anahtarı asla argüman olarak almaz (ekosuz istem ya da stdin).
- **Tam ekran metin arayüzü** (`llm-router tui`, Bubble Tea v2): Pano, Anahtarlar, Sağlayıcılar, Yönlendirme, İstekler, Ayarlar sekmeleri; Basit panoyla aynı canlı veri (günlük/aylık grafik, sekiz kutu, sıralamalar, son istekler), anahtar oluştur/duraklat/göster/yenile/sil/master, sağlayıcı aç-kapat/anahtar gir/sına/model keşfi/model anahtarı, yönlendirme düzenleyicisi (web'deki gibi taslak: `s` kaydet, `u` at, çıkarken sorar; bilinmeyen alanlar korunur), canlı istek tablosu (hata süzgeci, metin süzgeci, ayrıntı), ayarlar (dil, kalite, paylaşımı kapat, parola, yedek). Sunucunun olay akışını izler (kopunca üstel bekleyerek yeniden bağlanır); başka yerde yapılan değişiklikler tuşa basmadan görünür. 80×24'ten büyük her boyutta çalışır, fare ve `NO_COLOR` desteklenir, Türkçe/İngilizce (`--lang` ya da sunucu dili; Ayarlar'da değişince hemen geçer).
- **Sunucu:** `GET /admin/api/overview` artık `persons_month` (bu ay anahtar başına istek/token/maliyet) taşır; anahtar/kişi değişiklikleri (oluştur, duraklat, sil, yenile, eşleştirme, davet, paylaşım) başarılı olunca `people` olayı yayımlar (SQLite değişiklikleri `config` olayı üretmediği için canlı arayüzler yenilensin diye).
- **Canlı eşzamanlılık:** tarayıcı arayüzü artık `config` ve `people` olaylarında da yenilenir; tarayıcı, komut satırı ve terminal arayüzü birbirinin değişikliklerini tuşa/yenilemeye basmadan görür.
- Komut satırı iyileştirmeleri: "Varsayılan kademe" artık "Varsayılan kalite" (bayrak adı `default-tier` aynı); `providers list` ham `stored` anahtar kaynağını "kayıtlı" olarak çevirir; `providers test` başarısızlığı iki kez değil bir kez yazar.
- **Belgeler:** README'lere (TR/EN) metin arayüzü ve komut satırı ekran görüntüleri eklendi (uydurma verili demo örneğinden); `.gitignore` düz metin anahtar içeren yedek dosyalarını (`tekno-llm-router-*.json`) dışarıda tutar.

## 3.0.2 — 2026-12-10

- **Özel yönlendirmede sessiz geçiş** ("Hata olursa sonrakine geç" modu, boş mod dahil; `round_robin`/`random` değişmedi): sağlayıcıdan gelen her hata (400/413/422 dahil) sessizce sıradaki modele geçer, istemci sağlayıcı hata metnini görmez. Tüm adaylar tükenirse istemciye genel `503` + `route_exhausted` ("Bu yönlendirmedeki modellerin hiçbiri yanıt veremedi. …") döner; gerçek hata istek kaydında ve denemelerde kalır. Akışlı isteklerde 200 gelip ilk SSE olayı hata olan yanıt da başlıklar yazılmadan önce yakalanıp sıradakine geçilir. Sağlayıcıya 3 sn içinde bağlantı (DNS+TCP+TLS) kurulamazsa aday atlanır (`timeout`); bağlandıktan sonra yavaş yanıtlayan model kesilmez. 400 için soğuma eklenmedi.
- **Basit pano sırası:** ekran artık grafiklerle başlar (günlük + aylık grafik, altında sekiz sayı kutusu); Durum ve API anahtarları kartları en alta, sağlayıcılar + temel ayarların altına taşındı.

## 3.0.0 — 2026-12-09

- **Basit | Gelişmiş kip anahtarı** (üst çubuk, klavyeyle kullanılabilir). Gelişmiş, eski arayüzün aynısıdır. **Basit** kip yan menüyü gizleyip (en çok 1560 px genişliğe ölçeklenen) tek ekranlık bir "Pano" gösterir: üstte iki kompakt kart (Durum: adres + ağ paylaşımı anahtarı; API anahtarları: tek satırlık anahtarlar, "+ Yeni anahtar" penceresi), ardından **Kullanım** (sekiz kutu, 30 günlük İstek/Token/Hata grafiği, 12 aylık grafik, bu ay en çok kullanılan 6 model, sağlayıcılar ve anahtar başına bugünkü kullanım sıralamaları, son 8 istek tablosu; sıralamalar istek sayısına göre), dengeli ızgarada **Kotalar** (salt okunur; Command Code canlı verisinin en önemli 5 değeri etiketli, kalanı "Ayrıntı" açılırında; boş "kota girilmedi" kutuları gizli), yan yana sağlayıcılar (aç/kapat, "Anahtar ekle" penceresi: anahtarı kaydeder, sağlayıcıyı açar, bağlantıyı sınar) ve temel ayarlar (kalite kademesi, tema, yedek al, parola değiştir) ve dikkat satırları. Diğer her şey "Gelişmiş'te aç" bağlantılarıyla açılır. Basit ekran canlı yenilenir; açık anahtar, yazılan metin ve açık pencereler bozulmaz.
- **`ui_mode` ayarı** (`basic|advanced`, `PUT /admin/api/settings`, `GET /admin/api/me`). Varsayılan `basic`; bu alanı taşımayan eski yedekler/yapılandırmalar Basit kipte açılır. Kip yalnız gösterimi değiştirir.
- **Anahtarlar: duraklat/sürdür ve kalıcı silme ayrıldı.** `disabled` artık "duraklatılmış"tır (`POST /admin/api/people/{id}/enabled`, geri alınabilir); `DELETE /admin/api/people/{id}` gerçek ve kalıcı silmedir. master duraklatılamaz/silinemez (409), yalnız yenilenir. 2.x'te "iptal" edilmiş (revoked) anahtarlar ilk açılışta silinmiş sayılır. Gelişmiş Genel bakış ve Paylaşım listeleri duraklatılmış anahtarları etiketle gösterir, "Sürdür/Duraklat" ve kalıcı "Sil" sunar.
- **Parola değiştirme** arayüzden (`POST /admin/api/password`): mevcut + yeni (en az 12 karakter); diğer oturumlar kapanır, bu oturum açık kalır.
- **Varsayılan kalite kademesi** (`PUT /admin/api/routing/default-tier`): yalnız `auto` isteklerinin kademesini değiştirir; kurallara/rotalara dokunmaz.
- **Paylaşımı kapatma** (`POST /admin/api/sharing/off`).
- Arayüz: sıralama listeleri (`rankList`) istek sayısına göre sıralanır, uzun model adları kartın dışına taşmaz (tam ad `title`'da); Gelişmiş kota kartında epoch zaman damgaları yerel tarih olarak gösterilir; yanlış parola yanıtı (401) artık oturum düşmesi sayılmaz (`/password`); `keyEye` göz işareti saklı olmayan anahtarlar için açıklama gösterir.
- Giriş: terminalden kopyalanan parolanın başındaki/sonundaki boşluk ve satır sonu yok sayılır; `--reset-admin` parolayı satır başında tek başına yazar (kopyalarken boşluk gelmez).

## 2.0.4 — 2026-12-09

- **Master API anahtarı:** tek, kalıcı ve her zaman görülebilen anahtar; uygulama başlarken yoksa oluşturulur. Hızlı paylaşım artık varsayılan olarak master anahtarı kullanır; ayrı anahtar için "API anahtarı üret".
- **Göz işareti:** uygulama anahtarlarının yanında tam anahtarı gösterir/gizler ve kopyalar. Anahtarlar kasayla şifreli saklanır (bu sürümden önce üretilenlerin yalnız özeti vardır, gösterilemez).
- Yedek içe aktarmada her makinenin kendi master anahtarı korunur.

## 2.0.3 — 2026-12-09

- Hızlı paylaşımda API adresi artık makinenin gerçek (varsayılan yoldaki) yerel adresidir. VirtualBox/VMware/Hyper-V/WSL gibi sanal bağdaştırıcıların adresleri (ör. 192.168.56.1) seçilmez; Windows bağdaştırıcı adları da tanınır.

## 2.0.2 — 2026-12-09

- Yapılandırma içe aktarmada varsayılan mod "Tamamen değiştir" oldu: başka makineye aktarılan yedekte hedefte kalan fazladan (hazır gelen) sağlayıcılar artık listeye gelmez. "Birleştir" seçeneği duruyor, açıklaması netleştirildi.

## 2.0.1 — 2026-12-09

2.0.0 paketleri eski commit'ten derlenmişti; bu sürüm 2.0.0'daki tüm değişiklikleri (kod incelemesi düzeltmeleri, yönlendirme düzenleyici, gerçek istek-yanıt model kontrolü, Kaydet tuşu, sağlayıcı adres düzenleme) güncel paketle sunar. Yeni özellik yoktur.

## 2.0.0 — 2026-12-06

Sürüm 1 (0.2.26) `v1` dalında ve `v1.0` etiketinde olduğu gibi saklanır.

### Yeni

- Yönetim ekranına **Temalar** bölümü: Prizma (varsayılan, derinlikli ve canlı renkli), Sinyal (açık/koyu) ve Klasik (önceki arayüz). Seçim sunucuda saklanır.
- **Kotalar**: Claude abonelik kotası (Claude Code girişinden, 5 saat ve haftalık pencere), Command Code canlı kredi bilgisi (sağlayıcı anahtarıyla, resmî olmayan uç), Alibaba Cloud kotası (kurulu Bailian CLI varsa okunur, yoksa kurulum açıklaması), ayrıca elle girilen üçüncü taraf kotaları.
- Genel bakış kompakt: bağlantı bilgileri ve API anahtarları tek satırlık açılır satırlar; günlük kullanım alan grafiği (imleç/klavye ile okunur), gösterge kutularında küçük çizgi grafikler, sıralama listelerinde pay yüzdesi.

- Yönlendirme düzenleyici: **sürükle-bırak sıralama** (≡ tutamacı), **Sırala** menüsü (en ucuz, en pahalı, en hızlı, en kaliteli), **toplu seçip silme** ve pencere boyunca uzayan listeler.
- **İstemle yönlendirme doldurma**: serbest metin tarif seçici model tarafından ölçüte çevrilir; süzme, sıralama ve adet kodla uygulanır.
- Claude Code köprüsünde `fable` ve tam Claude model kimlikleri.

### Düzeltilen

- **Kod incelemesi (2026-12-09):** istek yolu, yönetim, depo, yapılandırma, güvenlik ve arayüzde çok sayıda mantık/kodlama hatası düzeltildi (ayrıntı: `docs/KOD-HARITASI.md`). Öne çıkanlar: oturum sabitlemenin hassas/yasak filtrelerini atlaması, upstream kimlik hatalarının istemciye sızması, Responses/Gemini araç çağrısı dönüşümleri, claude-bridge'e tarayıcıdan erişim, `--reset-admin` sonrası geçerli kalan oturumlar, kişi anahtarı sıfırlamanın iptal edilmiş kişiyi geri açması, yedek içe aktarmada güvenlik kontrollerinin atlanması, ayarların kısmi gövdeyle sıfırlanması.
- `connect`: `--pin` verilmezse artık normal sertifika doğrulaması yapılır (kendinden imzalı sunucular için `--pin` gerekir).

- Düşünen modellerin istediği `reasoning_content` eksik olduğunda 400 ile düşmek yerine boş alanla yeniden deneme ve sonraki modele geçiş.
- Yeniden sıralama sırasında yönlendirme modunun sıfırlanması.

- Her ayar kaydında yeni bir model kontrol zamanlayıcısı başlıyor ve kendini çoğaltıyordu.
- Model kontrolü geçici hatada modeli yönlendirmelerden siliyor ve kalite etiketlerini eziyordu.
- Yanlış anahtar yasağı anahtarsız sahibi de kilitliyordu; kimlik başlıklarına herkesten güveniliyordu.
- Bulut modelinden yerel modele yedek geçiş çalışmıyordu; yedek geçişte eşzamanlılık yuvası sızıyordu.
- Fiyatı girilmemiş modeller API anahtarı olanlara kapalıydı.
- Gemini `countTokens` gerçek üretim çalıştırıyordu.
- macOS'ta tüm sağlayıcı anahtarları tek anahtarlık kaydına yazılıyordu (anahtarları yeniden girin).
- Araç çağrısı geçmişi Anthropic biçimine bozuk çevriliyordu; görseller ve çoklu sistem mesajları sessizce kayboluyordu; akış çevirisi geçersiz JSON üretebiliyordu.
- Model listesi eksik geliyordu: Anthropic uyumlu uçlarda sürüm başlığı eksikti ve liste 20'de kesiliyordu, Gemini kimlikleri katalogla eşleşmiyordu; yönlendirme sayfası artık etkin her sağlayıcının listesini oturumda bir kez çekiyor.
- Model kontrolünde kapalı veya kesin ret (401/403/404) alan model yönlendirme tablosundan da kaldırılıyor; yeni modeller testten sonra yönlendirmeye ekleniyor.
- Deneme kutusu açılışta "routes is not defined" hatası veriyordu.
- Arayüz: ortalama süre yuvarlanmıyordu, durum etiketi `[object HTMLSpanElement]` yazıyordu, hiç kullanılmamış anahtarın tarihi `01.01.1` görünüyordu.


## 0.1.0 — 2026-12-03

İlk çalışan sürüm. Aşama 1a, 1b, 2b ve 2c çekirdeği; 2a'nın büyük kısmı. Para bütçesi ekrandan kaldırıldı; yerine istek/token limitleri geldi.

### Eklenen

- Go ile tek çalıştırılabilir `llm-router`; arayüz ikiliye gömülü, CDN yok.
- SQLite (cgo'suz `modernc.org/sqlite`) tek dosya; yapılandırma tek JSON dosyası.
- OpenAI Chat Completions ve Anthropic Messages girişleri; akışlı ve akışsız.
- Sağlayıcı uyarlayıcıları: Anthropic, OpenAI, Google Gemini, DashScope, OpenRouter, LM Studio, Claude Code köprüsü (abonelik CLI), özel OpenAI/Anthropic uyumlu adres.
- LM Studio bağlantı testi yerel `/v1/models` listesini içe aktarır; Ollama sağlayıcısı kaldırıldı ve eski yapılandırmalar otomatik taşınır.
- Aynı biçimde yalnız `model` alanını değiştiren bayt korumalı geçiş; biçim çevirisinde düşünme blokları, araç kimlikleri ve önbellek işaretleri korunur, taşınamayan parametre görünür uyarı üretir.
- `auto`, `auto/ekonomik`, `auto/dengeli`, `auto/en-iyi`; oturum sabitleme, 45 dk boşta düşme, elle seçim.
- 5×3 yönlendirme tablosu; kalite eşiği, en ucuz sağlıklı seçim, yedek zinciri; hata/429/500/ret üzerine geçiş.
- Sağlayıcı kullanımından token sayaçları; isteğe bağlı arka plan maliyet alanları (yönetim ekranında gösterilmez).
- Eşzamanlı isteklerde güvenli sağlayıcı/kişi istek ve token limitleri; 429 + Retry-After; limit dolunca yedek hedef.
- Yönetim ekranı Türkçe/İngilizce: Genel bakış, Sağlayıcılar, Yönlendirme, İstek akışı, Limitler, Paylaşım, Ücretsiz kaynaklar, Deneme kutusu, Ayarlar.
- Host ve Origin denetimi, ayrı yönetim portu, CSRF, oturum çerezi, argon2id yönetim parolası, ilk açılışta bir kez gösterme.
- Kişi/uygulama anahtarları: bir kez gösterme, SHA-256 özet, model listesi, istek/token limiti, hız, eşzamanlılık, son kullanma, durdurma; davet ve eşleştirme.
- Paylaşım: kapalı/yerel ağ/internet, arayüz ve CIDR, tünel dinleyicisi, kimlik başlığı, otomatik kapanma, herkesi kes.
- Yerel ağ TLS'i ve davette SPKI parmak izi.
- `llm-router-connect`: anahtarlık/0600 dosya, eşleştirme, yerel köprü, Ed25519 imzalı istek, nonce replay reddi, SPKI pinleme, durum.
- Ücretsiz kaynak araması: hazır menü/sorgu kutusu yok; tek düğmeyle internette (Hacker News + GitHub + resmî dizin) kalıcı/geçici ücretsiz sağlayıcı araması, seçip toplu ekleme (kapalı kart), kaynak/topluluk sonuçlarını yalnız referans olarak gösterme, güven sınıflaması, kota takibi ve yedekleme.
- Deneme kutusu: göndermeden görev/model/gerekçe/tahmini token.
- Kural dışa/içe aktarma, sürüm geçmişi, geri alma; sağlık ve denetim ekranı.
- Sahte sağlayıcılarla uçtan uca testler; 50 eşzamanlı sağlayıcı limiti, güvenlik ve eşleştirme testleri.

### Kısmi / yok

- B14, B15, C5–C13'ün büyük kısmı, A8, A9, D4, E4'ün rota kırılımı, E6'nın oturum bazlı hâli, F2, F4, G8 akışı, H15/H16 otomasyonu, H18–H20, I10, J10.
- Sağlayıcıya effort enjeksiyonu yalnız çağıranın parametreleriyle sınırlı.
- Kişi `reset_interval` limit penceresini değiştirmiyor.