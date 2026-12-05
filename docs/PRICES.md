# Fiyat kaynakları ve doğrulama

> Bu belge Türkçedir. English docs: [README.md](../README.md)


Doğrulama tarihi: **2026-12-03**. Her satır katalogda `source_url` ve `verified_at` taşır. 30 günden eski satırlar yönetim ekranında uyarır.

Bu tablo bir kopyadır; gerçek kaynak yapılandırmadaki model satırlarıdır. Fiyatlar USD / 1M token.

## Anthropic

Kaynak: <https://docs.anthropic.com/en/docs/about-claude/pricing>

| Model | Girdi | Çıktı | Cache yazma (5m) | Cache okuma |
|---|---:|---:|---:|---:|
| Claude Fable 5.2 | 8.00 | 40.00 | 10.00 | 0.20 |
| Claude Opus 5.5 | 4.00 | 20.00 | 5.00 | 0.20 |
| Claude Sonnet 5.5 | 2.00 | 10.00 | 2.50 | 0.10 |
| Claude Haiku 5.5 (≤100k) | 0.10 | 0.50 | 0.125 | 0.01 |
| Claude Haiku 5.5 (>100k) | 0.50 | 2.50 | 0.625 | 0.05 |

## OpenAI

Kaynak: <https://platform.openai.com/docs/pricing>

| Model | Girdi | Çıktı | Cache yazma (30m) | Cache okuma |
|---|---:|---:|---:|---:|
| GPT-6.2 Astra | 8.00 | 40.00 | 10.00 | 0.40 |
| GPT-6.2 Sol | 2.00 | 10.00 | 2.50 | 0.10 |
| GPT-6 Astra | 10.00 | 50.00 | 12.50 | 1.00 |
| GPT-6.1 Sol | 2.00 | 10.00 | 2.50 | 0.10 |

## Google Gemini

Kaynak: <https://ai.google.dev/gemini-api/docs/pricing>

| Model | Girdi | Çıktı | Cache okuma | Not |
|---|---:|---:|---:|---|
| Gemini 4 Carbon | 4.00 | 20.00 | 0.20 | Örtük önbellek |
| Gemini 4 Neon | 3.00 | 15.00 | 0.15 | Örtük önbellek |
| Gemini 4 Hydrogen | 1.50 | 7.50 | 0.075 | Ücretsiz katman var |
| Gemini 2.5 Flash-Lite | 0.10 | 0.40 | 0.01 | Ücretsiz katman var |

## Alibaba DashScope (International)

Kaynak: <https://www.alibabacloud.com/help/en/model-studio/model-pricing>

| Model | Girdi | Çıktı | Cache yazma | Cache okuma |
|---|---:|---:|---:|---:|
| Qwen4 Max | 1.50 | 4.50 | 1.875 | 0.15 |
| Qwen3.8 Max | 2.00 | 6.00 | 2.50 | 0.20 |
| Qwen3.7 Plus (≤256k) | 0.40 | 1.60 | 0.50 | 0.04 |
| Qwen3.7 Plus (>256k) | 1.20 | 4.80 | 1.50 | 0.12 |
| Qwen3.8 Flash | 0.15 | 0.47 | 0.1875 | 0.015 |
| DeepSeek V4.1 Flash (peak) | 0.30 | 1.20 | 0.375 | 0.03 |
| DeepSeek V4.1 Flash (off-peak) | 0.15 | 0.60 | 0.1875 | 0.015 |

DeepSeek off-peak: 22:00–08:00 UTC+8, çarpan 0.5. Fiyat tablosunda saat penceresi olarak modellenmiştir.

## OpenRouter

Kaynak: <https://openrouter.ai/api/v1/models> (anahtar gerektirmez)

| Model | Girdi | Çıktı | Cache yazma | Cache okuma |
|---|---:|---:|---:|---:|
| anthropic/claude-fable-5.2 | 8.00 | 40.00 | 10.00 | 0.20 |
| openai/gpt-6.2-sol | 2.00 | 10.00 | 2.50 | 0.10 |
| google/gemini-4-hydrogen | 1.50 | 7.50 | — | 0.075 |
| qwen/qwen4-max | 1.425 | 4.275 | 1.78125 | 0.07125 |

OpenRouter alt sağlayıcı listesi varsayılan olarak `anthropic, openai, google-ai-studio, alibaba, deepseek` ile sınırlıdır; yönetim ekranından değiştirilebilir.

## LM Studio

Yerel OpenAI uyumlu sunucu (`http://127.0.0.1:1234/v1`); marjinal ücret yok, anahtar gerekmez. Model listesi bağlantı testiyle `/v1/models` uç noktasından alınır. Kaynak: <https://lmstudio.ai/docs/developer/openai-compat>.

## Yenileme

1. Sağlayıcının resmî fiyat sayfasını açın.
2. Yönetim → Yönlendirme → model satırındaki fiyatları ve `Doğrulama` tarihini güncelleyin.
3. Kaynak bağlantısını kontrol edin; boş bırakmayın.
4. `go test ./...` çalıştırın (fiyatlar testlerde sabit sahte katalogla doğrulanır).