# Claude Code Köprüsü (abonelikle yerel kullanım)

> Bu belge Türkçedir. English docs: [README.md](../README.md)


Bu özellik, **Claude Pro/Team aboneliğini** llm-router üzerinden kullanmak için
resmî `claude` CLI'sini yerel bir köprüyle OpenAI uyumlu uca bağlar.

```
Uygulama → llm-router (127.0.0.1:8787) → claude-bridge (127.0.0.1:8791) → claude -p
```

## Önce oku: sınırlar ve riskler

- **Claude aboneliği API değildir.** Anthropic, Pro/Max/Team kimlik bilgilerinin
  üçüncü taraf uygulamalara aktarılmasını veya başkaları adına yönlendirilmesini
  yasaklar. Bu köprü yalnız **kişisel, tek kullanıcılı, yerel** denemeler içindir.
- Köprü **token kopyalamaz**; resmî ve değiştirilmemiş `claude` ikilisini
  kullanıcının kendi oturumuyla çalıştırır. Yine de Anthropic bu kullanımı
  "ürün arka ucu" sayarsa erişimi kısıtlayabilir.
- **Paylaşıma açmayın.** `sharing.mode` internet/LAN yapılmamalı; köprü yalnız
  `127.0.0.1` dinler.
- Her istek yeni bir `claude -p` süreci başlatır: ~2–4 sn gecikme ve Claude Code
  sistem bağlamı nedeniyle **istek başına ~80 bin önbellek token'ı**. Abonelik
  haftalık limiti API'ye göre çok daha hızlı tükenir.
- Araçlar kapalıdır (`--tools ""`): model dosya/komut çalıştıramaz. Görsel ve
  gerçek tool-calling desteklenmez; yalnız metin.

## Gereksinimler

1. `claude` CLI kurulu ve giriş yapılmış olmalı:
   ```sh
   claude --version
   claude auth status   # loggedIn: true, authMethod: claude.ai
   ```
2. `ANTHROPIC_API_KEY` ortam değişkeni **ayarlı olmamalı** (köprü alt süreçte
   temizler; yine de kabuğunuzda olmasın).

## Kurulum (otomatik)

Laptop'a normal dağıtım:

```sh
cd /root/llm-router
make deploy-laptop
```

Bu komut şunları yapar:

- `claude-bridge` ikilisini derler → `~/.local/bin/claude-bridge`
- `llm-router-claude-bridge.service` kullanıcı servisini kurar ve başlatır
  (`127.0.0.1:8791`)
- llm-router'ı yeniden başlatır; yapılandırmaya `claudecode` sağlayıcısı ve
  `claudecode/sonnet|opus|haiku` modelleri eklenir.

Kontrol:

```sh
systemctl --user status llm-router-claude-bridge
curl -s http://127.0.0.1:8791/health
curl -s http://127.0.0.1:8791/v1/models
```

## Kullanım

Yönetim ekranı (`http://127.0.0.1:8788`) → **Sağlayıcılar** → *Claude Code
(abonelik)* kartı üstte görünür. **Test** yalnız `/v1/models` sağlığını yoklar,
`claude` çalıştırmaz.

İstemci tarafında modeli seç:

```sh
curl http://127.0.0.1:8787/v1/chat/completions \
  -H "Authorization: Bearer <llm-router-anahtarı>" \
  -H "Content-Type: application/json" \
  -d '{"model":"claudecode/sonnet","messages":[{"role":"user","content":"Merhaba"}]}'
```

`stream: true` desteklenir (SSE). Model adları: `claudecode/sonnet`,
`claudecode/opus`, `claudecode/haiku`.

## Kapatma

```sh
systemctl --user disable --now llm-router-claude-bridge.service
```

Yönetim ekranından sağlayıcıyı devre dışı bırakabilir veya karttaki **Kaldır**
ile sıfırlayabilirsiniz.
