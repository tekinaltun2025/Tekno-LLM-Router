# Güvenlik modeli ve bilinen sınırlar

> Bu belge Türkçedir. English docs: [README.md](../README.md)


## Varsayılanlar

- API, yönetim ve bağlantı köprüsü yalnız `127.0.0.1` üzerinde dinler.
- Paylaşım varsayılan kapalıdır. Açmak için en az bir etkin kişi anahtarı gerekir.
- Tanımlanmamış her HTTP yolu 404'tür. API dinleyicisinde yönetim ucu, yönetimde API ucu yoktur.
- Yönetim ekranı ayrı portta, ayrı Host/Origin kapısında ve yalnız loopback kaynağından erişilebilir.

## Kimlik ve sırlar

- Yönetim parolasını ilk kurulumda kullanıcı belirler (en az 6 karakter; tarayıcı, `llm-router tui` ya da `llm-router password`); hiçbir parola üretilip gösterilmez. Yalnız argon2id özeti saklanır. Kurulum ucu (`/admin/api/setup`) yalnız parola yokken çalışır, yalnız loopback yönetim dinleyicisinden erişilir.
- Kişi anahtarları 32 bayt rastgelelik taşır; yalnız SHA-256 özeti saklanır. Düz anahtar yalnız oluşturma yanıtında ve eşleştirme tesliminde bir kez görünür.
- Sağlayıcı anahtarı sırasıyla ortam değişkeni, işletim sistemi anahtarlığı, `master.key` (0600) ile şifrelenmiş yerel kasa olarak çözülür. Hiçbir uç anahtarı döndürmez; kayıtlar ve hata mesajları anahtarı içermez.
- Bağlı cihaz anahtarı Ed25519'dur. Özel anahtar cihazdan çıkmaz. Sunucu, kişi anahtarına bağlı cihaz için imza ve tek kullanımlık nonce ister; çalınan kişi anahtarı başka makinede çalışmaz.

## Ağ ve SSRF

- Sağlayıcı adresi yapılandırmadan gelir; istek gövdesi hedef belirleyemez.
- Özel sağlayıcı adresi ancak başarılı bağlantı testinden sonra onaylanır.
- `SafeClient` yönlendirmeleri izlemez, proxy ortam değişkenlerini kullanmaz, DNS'i dial anında yeniden çözer ve tüm adresleri denetler.
- Bulut metadata adresleri (`169.254.169.254`, `100.100.100.200`, `fd00:ec2::254`, `168.63.129.16`) özel ağ izni verilse bile engellidir.
- Düz HTTP yalnız açıkça yerel/özel işaretlenmiş sağlayıcılarda kabul edilir.

## Host, Origin, CORS

- Host ve Origin her kapıda denetlenir; `127.0.0.1` istekleri de muaftır değildir.
- Joker CORS yoktur; yalnız tam eşleşen Origin'e `Access-Control-Allow-Origin` yazılır.
- Yerel ağda kaynak IP, seçilen arayüzün alt ağına ve/veya açık CIDR listesine uymalıdır.
- Tünel modunda isteğe bağlı olarak `Tailscale-User-Login`, `Cf-Access-Authenticated-User-Email` veya `X-Tunnel-Identity` başlığı istenir.

## Limitler ve kötüye kullanım

- Sağlayıcı ve kişi başı istek/token limitleri istek gitmeden ve eşzamanlılıkta korunur.
- Hatalı anahtar denemeleri 15 dakikada 5 hatadan sonra 15 dakika geçici yasak üretir ve denetim kaydına yazılır.
- Kişi başı RPM/eşzamanlılık ve günlük/aylık istek/token limiti; aşımda 429 + `Retry-After`.
- Her istek ve her deneme ayrı kaydedilir; misafir kaydını yönetici görüntülediğinde bu da denetime yazılır.

## Kayıt gizliliği

- Varsayılan yalnız metadatadır (model, sağlayıcı, token sayıları, süre, gerekçe).
- İçerik kaydı varsayılan kapalıdır; açılırsa sürelidir, yalnız yerel dosyada tutulur ve misafir isteklerinde daima kapalıdır.
- Saklama süresi ve kendiliğinden temizlik vardır (10 dakikalık bakım döngüsü).

## Bilinen sınırlar

- Yönetim ekranı HTTP'dir (loopback). Makinede kötü niyetli bir yerel süreç zaten kullanıcı yetkilerine sahiptir; yine de CSRF ve Origin/Host denetimi uygulanır.
- TLS pinleme bağlantı uygulamasındadır; tarayıcı tabanlı istemciler için değil.
- Tailscale/Cloudflare tünelinin kendisi bu program tarafından kurulmaz; yalnız güvenli biçimde arkasına yönlendirilecek dinleyici açılır.
- İmzalı kurulum paketleri yoktur (ücretli kod imzalama sertifikası gerekir).
- Gömülü ağ / mDNS yoktur.
- İçerik kaydı küresel bir seçenektir; istek/oturum bazlı değildir.
- Sağlayıcıya `effort` enjeksiyonu yalnız çağıranın kendi `thinking`/`reasoning_effort` parametreleriyle sınırlıdır.