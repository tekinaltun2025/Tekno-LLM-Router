# Tekno LLM Router — Kod Haritası ve Devam Rehberi

Bu dosya, kod tabanını yeniden taramadan hızlıca devam edebilmek için yazıldı. Son tam inceleme: **2026-12-09** (sürüm 3.0.2). Satır numaraları zamanla kayar; **işlev/dosya adlarına** güvenin, satırı `grep -n` ile bulun.

## 1. Bir bakışta

- Go (modül `github.com/tekinaltun/llm-router`), tek ikili `llm-router`; yönetim arayüzü `internal/admin/ui/` altında gömülü (`go:embed`), vanilla JS (`h()` DOM kurucusu, CSP `script-src 'self'`).
- Yardımcı ikililer: `cmd/claude-bridge` (yerel `claude -p` abonelik köprüsü, OpenAI uyumlu, 127.0.0.1:8791), `cmd/llm-router-connect` (istemci eşleştirme/imzalı köprü).
- Depolama: yapılandırma `config.json` (JSON), SQLite `router.db` (WAL, tek bağlantı), şifreleme anahtarı `master.key` (sağlayıcı sırları AES-GCM).
- Portlar: API 8787, yönetim 8788 (yalnız loopback), claude-bridge 8791.
- Sürüm dosyası `VERSION`, değişiklikler `CHANGELOG.md`.

## 2. Yerel kurulum (geliştirme makinesi)

- Çalışan ikili: `~/.local/bin/llm-router` (+ `claude-bridge`); ayar `~/.config/llm-router/config.json`; veri `~/.local/share/llm-router/` (`router.db`, `master.key`, `snapshots/`).
- systemd kullanıcı servisleri: `llm-router.service`, `llm-router-claude-bridge.service`, `llm-router-tunnel.service`.
- **Kaynaktan yerele dağıtım:** `scripts/deploy-local.sh` (derler, ikiliyi değiştirir, servisleri yeniden başlatır). Ardından tarayıcıda Ctrl+Shift+R.
- Yönetim parolası yalnız argon2id özeti olarak saklanır; unutulursa `llm-router --reset-admin` yeni parola üretir.
- Gerçek kullanımdaki router başka bir makinede (adresi `.101` ile biter); oraya buradan kurulum yapılmaz.

## 3. Katmanlar ve paketler

### İstek yolu (çekirdek)
- **internal/proxy** — HTTP giriş yüzeyi. `proxy.go`: `APIHandler` (rotalar), `handle` (parse→plan→önbellek→execute), `plan` (CheckPerson + `Engine.Decide`), `handleGemini`, `models`, `usageMe`. `execute.go`: `execute` (aday döngüsü: ücretsiz kota → Resolve → CheckProvider → Acquire → ToUpstream → Build → Do → durum sınıflama → yedeğe geçiş), `streamSuccess`, `finish` (kayıt, iade, olay), `classifyStatus`, `markFailure` (üstel soğuma), `heartbeatWriter`. `auth.go`: `authenticate` (anahtar→kişi, yasak, hız sınırı, cihaz imzası), `extractKey`. `errors.go`: biçime göre hata yazımı. `pair.go`: cihaz eşleştirme.
- **internal/codec** — biçim ayrıştırma/dönüştürme. `parse.go` (`Parse`, `parseOpenAI/Anthropic/Responses/Gemini`, `Estimate`, `deriveNeeds`), `translate.go` (`ToUpstream`, `RewriteModel`, `anthropicToOpenAI`, `openAIToAnthropic`, `responsesToOpenAI`, `geminiToOpenAI`, `TranslateResponse`, `AddEmptyReasoningContent`), `sse.go` (`RelayStream`, `relaySame`, `relayOpenAIToAnthropic`, `relayAnthropicToOpenAI`), `usage.go`, `cache.go` (Anthropic önbellek işareti).
- **internal/router** — model seçimi. `Decide` (özel rota → manuel → oturum pin → kural hücresi + filtre + en ucuz sıralama + yedek zinciri), `decideCustomRoute` (sıralı / random / round_robin), `filterCandidates`, `routeCandidates`, `decideManual`, `detectTask`, `RebindAfterFailover`, `healthOK`, `isLocal`, `capsOK`.
- **internal/core/types.go** — ortak tipler: `ChatRequest/Message/Content`, `Usage`, `Price` (+`RatesFor`, `ComputeCost`), `Model` (`Quality`, `Speed`, `Enabled`, `AutoDisabled`), `Decision/Candidate`, `RequestRecord`.
- **internal/provider/provider.go** — sağlayıcı anahtarı/URL çözümü ve upstream isteği. `Secret` (env > anahtarlık > vault), `Resolve`, `Build`, `Client` (SSRF korumalı), `TestConnection(With)`, `DiscoverModels`, **`ProbeModel`** (gerçek soru "7+5?" + yanıt okuma; model kontrolünün sınama adımı), **`Complete`** (yönetim işleri için düz metin çağrısı).
- **internal/limits, budget, ratelimit** — kişi/sağlayıcı istek-token limitleri (SQLite kovaları), USD bütçesi, bellek içi hız sınırı/eşzamanlılık/yasaklama/nonce.

### Altyapı ve güvenlik
- **internal/guard** — Host/Origin/kaynak ağı kapısı; SSRF: `IsBlockedIP`, `ValidateUpstreamURL(Basic)`, `SafeClient` (yönlendirme yok, dial anında IP kontrolü).
- **internal/secure** — rastgele jeton/API anahtarı, SHA-256 özet, argon2id parola, AES-GCM `Vault` (`master.key`).
- **internal/runtime** — dinleyici yaşam döngüsü: `desired` (admin / api-loopback / api-lan / api-tunnel), `Apply` (yeniden yapılandırma + geri alma), `startLocked`.
- **internal/state** — `App` (Config işaretçisi, `Update`: klonla→doğrula→kaydet→hook→hata olursa geri al), olay veriyolu, `ShareGate`.
- **internal/store/store.go** — SQLite katmanı (şema, requests/attempts, istatistik, oturumlar, kişiler/davetler/eşleştirmeler, admin oturumları, denetim, rezervasyon, sırlar, sağlık, kota, yanıt önbelleği, kural sürümleri, aday modeller, `Meta` anahtar-değer).
- **internal/config/config.go** — tipler, `Default`, `Load/Save`, `Normalize` (migrasyon, `NormalizeModelIDs`, `ensureClaudeCode`, `ensureToolCaps`, `migrateLocalProvider`), `Validate`, `Provider.ResolveBase`. `CustomRoute{Name, Models, Mode, Prompt}`.
- **internal/connect, devicesig** — istemci eşleştirme/imza (Ed25519), yerel köprü.
- **internal/freebie** — ücretsiz sağlayıcı keşfi (`Scan`, `Search`, `Add`, resmî katalog).

### Yönetim (internal/admin)
- `admin.go` (sunucu, `withAuth` oturum+CSRF, login, `me`, `overview`, `putConfig`), `settings.go` (ayarlar, sağlayıcı CRUD/test/anahtar/keşif, `discoverModels`, `withNewBase`, yönlendirme `getRouting/putRouting/validRouting`).
- **`modelcheck.go`** — model kontrolü: `startCheck(mode, scope, trigger)`, `runModelCheck` (1 keşif → 2 listeden düşme → 3 gerçek soru sınaması → sağlayıcı düzeyi koruma → uygulama → 4 yalnız YENİ modelleri iliştirme), `reasonLabel`, `pruneModel`, `saveCheckState/loadCheckState` (Meta), zamanlayıcı. Kesin ret: 401/403/404, boş/geçersiz yanıt; 400/429/5xx/zaman aşımı geçici.
- **`routeprompt.go`** — istemle yönlendirme doldurma: seçici LLM tarifi `promptSpec`'e çevirir; süzme/sıralama/adet kodla (`match`, `sortModels`); öznel ölçüt varsa kısa listeyi LLM sıralar.
- **`v3.go` (3.0 uç noktaları):** `POST /admin/api/password` (`changePassword`; giriş ekranıyla aynı sınırlayıcı, diğer oturumlar düşer, çağıranınki kalır: `Store.SetAdminHashKeepSession`), `PUT /admin/api/routing/default-tier` (`putDefaultTier`; yalnız `Routing.DefaultTier`, kural sürümü yazmaz; değer `GET /admin/api/routing` → `routing.default_tier`), `POST /admin/api/sharing/off` (`sharingOff`), `POST /admin/api/people/{id}/enabled` (`setPersonEnabled`: duraklat/sürdür), `shareGuardAfterRemoval` (H2). `ui_mode` (basic|advanced): `Config.UIMode`, `PUT /admin/api/settings {"ui_mode"}`, `GET /admin/api/me`.
- `sharing.go`, `quickshare.go` (paylaşım/kişiler/davet/eşleştirme), `limits.go`, `pricing.go`, `backup.go` (dışa/içe aktarma), `monitoring.go` (istekler, istatistik, SSE, playground, kural sürümleri), `freebies.go`, `quotas.go` + `quotas_ext.go` (Claude/Command Code/Alibaba kotaları).

### Arayüz (internal/admin/ui)
- Dosyalar: `index.html`, `basic.js` (3.0: Basit kip), `app.js` (~2500 satır), `i18n.js` (TR/EN sözlük; her iki sözlüğe aynı anahtar eklenmeli), `theme.js`, temalar `style.css` (Klasik), `theme-sinyal.css`, `theme-prizma.css` (varsayılan), `theme-picker.css`, `overview.css` (ortak: kat/grafik/kota/yönlendirme düzenleyici/model kontrolü stilleri).
- `app.js` bölümleri (işlev adlarıyla): durum `state`, `h()/t()/api()`, `boot`, `setupNav`, `go(section, {silent})` + `setContentFor(seq, …)` (eski render koruması), `renderOverview`, kota (`meter`, `quotaForm`, `renderQuotaCard`), `renderProviders` (+ `providerCard`, model kontrolü kartı `paintCheck/pollCheck`), `renderRouting` (taslak: `routeDraft`, `persistRoutes/saveRoutes/discardRoutes`; sürükleme `startDrag`; `sortRoute`; toplu seçim; istemle doldurma `promptBox`; model ağacı; gelişmiş kural tablosu), `renderRequests/openRequest`, `renderLimits`, `renderSharing`, `renderFreebies`, `renderPlayground`, `renderThemes`, `renderSettings`, `openModal`, `connectEvents` (tek EventSource, `quietRefresh`).

### Arayüz 3.0: Basit | Gelişmiş kip (`ui/basic.js`)
- **Yükleme:** `index.html` `basic.js`'i `app.js`'ten ÖNCE yükler (yalnız işlev bildirimleri + kendi durumu `B`; app.js globallerine çalışma anında erişir). Yeni statik dosya = `admin.go`'da `s.asset(...)` rotası + `index.html` etiketi (CSP `script-src 'self'`, satır içi betik yok). Ortak stiller `overview.css` sonunda ("3.0" bloğu): `.b-seg` (iki/üç bölmeli seçici), `.b-switch` (gerçek `<input type=checkbox role=switch>` + `.b-track`), `.b-*` pano sınıfları.
- **Kip:** sunucu `ui_mode` → `state.uiMode`; `isBasic()`, `applyMode()` (`document.body.dataset.mode` + üst çubuktaki `#mode-switch` düğmelerinin `aria-pressed`'i; `html[data-mode]` dark/light içindir, ÇAKIŞTIRMAYIN: gövdedeki `data-mode` ayrıdır), `setUIMode(mode, hedefBölüm)` (önce `PUT /settings`, sonra `go`), `openInAdvanced(bölüm)`. Basit kipte `go()` hangi bölüm istenirse istensin `"basic"`e çevrilir (tek ekran; başka bölüme yalnız `setUIMode("advanced", bölüm)` ile geçilir). Basit CSS ile yan menüyü gizler: `body[data-mode="basic"] .sidebar`.
- **Basit ekran:** `renderBasic(silent)` iskeleti BİR kez kurar (`buildBasic`: kart kapları `B.hosts.*`), `loadBasic` dört uç noktayı paralel çeker (`/overview`, `/people`, `/providers`, `/routing`), `paintAll` → `paintAttention/Status/Keys/Usage/Providers`, `syncSettings`, kota kartı (`renderQuotaCard(host, {basic:true})`, en çok 60 sn'de bir). Sayfa sırası: dikkat satırı → `.b-usage` (`paintUsage`; en üstte grafikler: `daily` = `seriesCard` İstek/Token/Hata sekmeli, `monthly` = `barChart`; altında `tiles` 8 kutu, `rkModels/rkProv/rkKeys` = `rankList` üçlüsü, `recent` = son 8 istek tablosu, satıra tıklayınca `openRequest`) → `quotas` → `.b-duo` (sağlayıcılar + temel ayarlar) → `.b-strip` (Durum + API anahtarları, en altta, yan yana, <900 px alt alta). Kapsayıcı en çok 1560 px; ızgaralar `.b-cols/.b-tiles/.b-qgrid` ile 380 px'e kadar çöker (her çocuk `min-width:0`). Yeni anahtar adı kutusu artık sayfada değil `newKeyModal()` penceresinde. Bölüm yeniden çizimi `patch(ad, imza, build)`: yalnız imza (JSON) değiştiyse kabı yeniden kurar, odaktaki `data-fk` öğesine odağı geri verir; günlük grafik sekmesi `B.dailyKind`'de saklanır (`seriesCard(..., {kind, onKind})`).
- **Kotalar (Basit):** `renderQuotaCard` Gelişmişle ortaktır, çatallanmaz; `basic` iken `.b-qgrid` (`auto-fit, minmax(320px,1fr)`, eşit yükseklik), boş paneller/uyarı kutuları çizilmez, uzun açıklamalar `b_q_*` kısa metinleriyle değişir, canlı dış veri `extBasic(fields, picks)` ile en çok 5 etiketli satır (`CC_PICKS`) + kapalı `<details>` "Ayrıntı"; `fmtExtValue` epoch zaman damgalarını yerel tarihe (her iki kipte), true/false'u Evet/Hayır'a (yalnız Basit) çevirir.
- **Canlı yenileme:** ikinci bir yoklama döngüsü YOK. Tek `EventSource` → `quietRefresh()`; `state.section === "basic"` ise `refreshBasic()` (üst üste çağrılar `B.running/B.again` ile birleşir). Korunanlar: açık anahtar metni (`B.revealed`, `keyEye(..., {initial,onChange})`), pencereler (`#modal-backdrop` içerikten bağımsız), seçici/tema `<select>` (yerinde güncellenir), grafik odaktayken (`patch(..., keepWhileFocused)`).
- **Ortak işlevler:** `keyEye` (3. parametre: `stored`, `initial`, `onChange`, `noCopy`), `pauseKey`, `reloadView(bölüm)` (Basit: `refreshBasic`, Gelişmiş: `go`), `saveTheme`, `downloadBackup`, `renderQuotaCard(host, {basic})`.
- **Tuzaklar:** (1) `api()` `/login` dışında 401'i oturum düşmesi sayıp giriş ekranını açar; `/password`'te yanlış parola 401 döner, bu yüzden `api()` `/password`'ü hariç tutar; hata nesnesinde `err.status`, `err.data` (429 `retry_after`) vardır. (2) Sağlık satırlarının `model_id` ön eki sağlayıcı kimliği olmayabilir (özel sağlayıcıda kısaltılır); eşleme `/routing` model listesinden (`d.modelProv`). (3) "Çalışan sağlayıcı yok" uyarısı: anahtar isteyen hazır sağlayıcı ya da bu ay başarılı istek almış yerel sağlayıcı yoksa çıkar (LM Studio/Claude Code varsayılan açıktır, tek başına sayılmaz). (4) Basit sağlayıcı anahtarı da `providerIsConfigured` ile aynı kümeyi listeler; sağlayıcı açma, güncel listeyi çekip yalnız `enabled`i değiştirir (özel sağlayıcıda önce adres testi). (5) Son aktif anahtar duraklatılır/silinirse sunucu paylaşımı kapatır (H2); Basit ekran her işlemden sonra `refreshBasic` ile bunu gösterir. (6) Test sırasında sayfadan çapraz-köken `fetch` CSP (`connect-src 'self'`) tarafından engellenir; testlerde Playwright `context.request` kullanın. (7) Gelişmiş Yönlendirme sayfası anahtarı olmayan sağlayıcılar için `/discover` çağırır, çevrimdışı/anahtarsız 502 konsola düşer (3.0 öncesi davranış).

## 4. Önemli davranışlar / tuzaklar

- **Yönlendirme düzenleyicisi taslakla çalışır:** değişiklikler `state.routeDraft`'a yazılır, sunucuya yalnız Kaydet gider. İstemle doldurma sunucuda çalışır; taslak varsa önce kaydedilir.
- **Config güncelleme:** `App.Update(func(c *config.Config) error)` yalnız kopya üzerinde çalışır; `Config()` canlı işaretçi döner ama yerinde DEĞİŞTİRİLMEMELİ (testlerde dilimleri kopyalayın).
- **Özel sağlayıcıda gerçek adres** `openai_base_url`/`anthropic_base_url` (BaseURL'den önceliklidir); adres değişince `withNewBase` / `putProviders` bunları taşır. Özel sağlayıcı adresi önce test edilip onaylanmalıdır (`markApproved`).
- **Model durumları:** `Enabled`, `AutoDisabled` (sistem kapattı), elle kapalı (`!Enabled && !AutoDisabled`) — elle kapatılana kontrol dokunmaz. Kapalı model yönlendirme tablosunda görünmez.
- **Sessiz geçiş (özel yönlendirme, mod fallback):** `Decision.SilentFailover` yalnız `decideCustomRoute` içinde, mod `random`/`round_robin` DEĞİLSE set edilir. `execute` bu durumda HTTP >=400'de `retry`'a bakmadan sıradakine geçer (`markFailure` yine yalnız `retry` sınıflarında); tüm adaylar bitince/denenemeyince istemciye genel 503 `route_exhausted` döner (`execResult.clientMsg/clientCode`; gerçek hata `rec.Error` ve attempts'te). Akışta `streampeek.go` (`peekFirstEvent`) başlıklardan önce ilk anlamlı SSE olayını denetler (hata olayı ya da olaysız bitiş = başarısız deneme; 64 KB'de karar çıkmazsa sorun yok; okunan önek geri verilir). `connectlimit.go`: `connectLimit` (3 sn) yalnız bağlantı süresini sınırlar (`httptrace.GotConn` + `WithCancelCause`, neden `errConnectTimeout`, sınıf `timeout`); bağlandıktan sonraki yavaş yanıt kesilmez. Testler: `internal/e2e/silent_failover_test.go`, `internal/proxy/streampeek_test.go`.
- **Düşünen modeller:** upstream 400 "reasoning_content" derse boş alanla bir kez yeniden denenir, hatırlanır (`needsReasoning`), olmazsa sonraki aday.
- **claude-bridge:** model kimlikleri `sonnet/opus/haiku/fable` ve `claude-…` (doğrulanmış) geçer; model kontrolü köprü modellerini abonelik kotası harcamamak için yalnız listede arar.
- **Parola/anahtar sızıntısı:** sohbet, günlük ve rapora sağlayıcı anahtarı yazdırmayın (`env_var` alanı bazen anahtarın kendisini taşır).

- **Kişi durumları (3.0):** `people.disabled` = duraklatılmış (geri alınabilir, `/enabled`); `people.deleted` = silinmiş (`DELETE`, geri alınamaz, her zaman `disabled` de 1, saklı tam anahtar `person_key:<id>` Meta'dan silinir). `ListPeople`/`CountPeople` silinmişleri vermez; `PersonByID`/`PersonByKeyHash` verir (geçmiş istek adları, auth zaten `Disabled` ile reddeder). `deleted` sütunu ALTER ile eklenir; sütun YENİ eklendiğinde bir kez `UPDATE ... SET deleted=1 WHERE disabled=1` (3.0 öncesi disabled=iptal). master duraklatılamaz/silinemez (409), yalnız sıfırlanır; `ensureMaster` silinmiş/duraklatılmış master'ı canlandırır (`Store.RestorePerson`). Yedek içe aktarmada aynı kimlik/özetli silinmiş satır `PurgeDeletedPerson` ile temizlenip yedekteki kişi geri yüklenir. `GET /admin/api/people` satırlarında `key_stored`.

## 5. Çalıştırma, test, dağıtım

- Test: `go test ./...` (bellek sınırlı makinede: `systemd-run --user --scope -p MemoryMax=6G -p MemorySwapMax=0 -- go test ./...`). Yarış denetimi: `go test -race ./...`. Biçim/vet: `gofmt -l .`, `go vet ./...`.
- Uçtan uca testler: `internal/e2e/` (sahte upstream, `adminLogin/adminDo`, `newModelCheckFixture`).
- Paket üretimi: `scripts/package.sh` → `dist/`; GitHub sürümü `gh release`. v2.0.0 etiketi önceki commit'lere taşınarak güncellendi (v1 dalı/etiketi V1'i saklar).

## 6. 2026-12-09 incelemesi — özet

Dört alanda (çekirdek istek yolu, yönetim/depo/yapılandırma, güvenlik/altyapı, arayüz) okuma incelemesi yapıldı; bulgular aşağıdaki başlıklarda düzeltildi (ayrıntı için git geçmişine ve CHANGELOG'a bakın). **Bilerek yapılmayanlar / açık borç** için bölüm 7.

### Düzeltilenler (özet; test dosyaları `*review*_test.go`)
- **İstek yolu:** oturum sabitleme sert filtreleri (Deny/Allow/Sensitive/yetenek) artık atlamıyor (`pinPassesFilters`); `isLocalURL` Hostname ile; yedek gevşetme Deny/Allow/fiyat tavanına uyar; istek sayaçları ret/hata durumunda iade edilir (`ReleasePerson/ReleaseProvider`); upstream 401/403 istemciye 502 + genel mesaj, anahtar parçaları maskelenir; HTTP 200 + `error` gövdesi başarısız sayılır; istemci kesince sağlık sayacı artmaz; Responses araç çağrıları/`tool_choice`, Gemini araç kimlikleri, `stop`→`stop_sequences`, boş argümanlar, tool_use `stop_reason`; kesik akış hatası, tek-Write SSE olayı, paralel tool_calls; `x-goog-api-key`; Gemini başlık/hassasiyet bayrakları; SafeClient önbelleği; kelime sınırlı görev tespiti.
- **claude-bridge:** Host/Origin denetimi, prompt stdin'den, süreç grubu öldürme + WaitDelay, akışta `is_error`, `--strict-mcp-config`, sinyalle düzgün kapanış, model kimliği düzenli ifadesi.
- **Altyapı:** runtime parmak izi + `Start` hata temizliği; `Update` serileştirme (`updMu`); `master.key` O_EXCL+fsync; parola doğrulama sertleştirme; `--reset-admin` oturumları siler; nonce TTL≥12 dk; guard ek CIDR + zaman aşımlı DNS; freebie resmî-host listesi ve kimlik türetme; connect pinsiz normal TLS doğrulaması (**davranış değişikliği:** kendinden imzalı sunucuya eşleşme artık `--pin` ister).
- **Yönetim/depo/yapılandırma:** `ResetPersonKey` kişiyi yeniden açmaz; içe aktarma `mode` zorunlu, güvenlik kontrolleri ortak (`admin/guards.go`), merge boş yedekle ezmez; `NormalizeModelIDs` ek alanlar; `PruneModelRefs`; Validate yinelenen model/boş quota kimliği; model kontrolü elle kapalıya dokunmaz, çıkarılan modeller yeniden açılınca rotalarına döner (`model_check_pruned`), zamanlayıcı Meta'dan `lastCheck`, en az 15 dk, Close iptal eder; Update hataları raporlanır; sağlayıcı adres onayı atlatması kapatıldı; onay+anahtar tek işlem (`ApprovePairingWithKey`); `putPerson/putLimits/putSettings` kısmi güncelleme; fiyat araştırması geçersiz fiyatı atlar; istemle doldurma boş sonuçta listeyi korur (422); CSRF sabit zamanlı, Secure çerez, login gövde sınırı; MonthlySeries taşması; sağlayıcı kimliği doğrulaması ve silmede referans/secret temizliği; tarama kilidi, kota hata önbelleği yok.
- **Arayüz:** tek seferlik olay bağlama/EventSource; sessiz canlı yenileme; eski render koruması (`setContentFor`); sürükleme hedef hesabı ve kopuk tutamaç; gelişmiş kural tablosunda kapalı birincil model korunur; "Etkin" kutusu yalnız `enabled` yazar (özel sağlayıcıda önce adres sınanır); çift tıklama kilidi (`routeBusy`); yeniden adlandırmada kural başvuruları taşınır; istem metni yeniden çizimde korunur; model kontrolü yoklaması sağlam; kota sıfırlanma saat dilimi; TLS/içerik alanları anında açılır; eksik çeviriler; dil düğmesi etiketi; freebies hata kimlikleri.


## 7. Açık borç / bilerek ertelenenler

- AES-GCM'de AAD yok (mevcut şifreli sırlarla uyumluluk için değiştirilmedi).
- `internal/connect` eşleşmesinde ilk bağlantıda araya girme (TOFU) tasarımı; tünel başlığı (`X-…-Login`) güven modeli.
- Gemini girişi + Anthropic upstream için yanıt dönüşümü yok (istek çevrilir, yanıt çevrilemez); yönlendirmede aday dışı bırakılmalı.
- Keşfedilen modellerde fiyat bilinmiyor (0) → "ücretsiz" sayılıyor; fiyat alanı "bilinmiyor" ayrımı yok.
- `classifyUnsetModels` keşfedilen modellerin kalite/hız etiketini her kayıtta yeniden hesaplar (elle düzeltme geri döner); `ensureClaudeCode` silinen satırları geri ekler.
- Tahmin: `Estimate` assistant araç çağrısı argümanlarını saymıyor.
- Ücretsiz kota hem `execute.go`'da hem `CheckProvider`'da sayılıyor (çift sayım).
- SQLite: tek bağlantı, audit tablosu budanmıyor, DSN yolu kaçışsız.
- Arayüz: modal erişilebilirliği (Esc/odak tuzağı), çevrilmemiş bazı sabit metinler, ölü anahtarlar (~48) ve ölü kod (`freebieCard/addFreebie/blockFreebie`).
