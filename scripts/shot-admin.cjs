// Gerçek yönetim ekranından ekran görüntüsü alır.
// Kullanım: node shot-admin.cjs <baseUrl> <password> <outDir> [lang]
// Örnek:    node shot-admin.cjs http://127.0.0.1:18988 <pw> /tmp/shot-en en
//
// Dil parametresi verilirse giriş sonrası arayüz o dile geçirilir; böylece
// İngilizce README'ye giden görüntülerin dili de İngilizce olur. Dosya adları
// dile göre öneklenir (en-*, tr-*).
const { chromium } = require(process.env.PW || '/home/tekinaltun/Documents/DijiAsistan/node_modules/playwright-core');
const fs = require('fs');
const path = require('path');

const [, , BASE, PASSWORD, OUT, LANG] = process.argv;

const wait = (ms) => new Promise((r) => setTimeout(r, ms));

(async () => {
  fs.mkdirSync(OUT, { recursive: true });
  const browser = await chromium.launch({
    executablePath: '/usr/bin/google-chrome',
    args: ['--no-sandbox', '--use-gl=swiftshader', '--enable-unsafe-swiftshader'],
  });
  const ctx = await browser.newContext({ viewport: { width: 1500, height: 950 }, deviceScaleFactor: 1 });
  const page = await ctx.newPage();

  await page.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
  await wait(800);

  // Giriş
  await page.fill('#password', PASSWORD);
  await page.click('#login-form button[type=submit]');
  await page.waitForSelector('#app:not([hidden])', { timeout: 20000 });
  await wait(1000);

  // İlk açılış onay penceresini kapat (her görünüşte)
  const dismissConsent = async () => {
    for (let i = 0; i < 3; i += 1) {
      const btn = page.getByRole('button', { name: /Okudum|understand|read and accept|I have read/i });
      if ((await btn.count()) === 0) return;
      await btn.first().click().catch(() => {});
      await wait(1200);
    }
  };
  await dismissConsent();
  await wait(500);

  // Arayüz dilini ayarla (görüntüler README'nin diliyle aynı olmalı).
  if (LANG === 'en' || LANG === 'tr') {
    await page.evaluate(async (l) => {
      await fetch('/admin/api/settings', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ language: l }),
      });
    }, LANG);
    await page.reload({ waitUntil: 'domcontentloaded' });
    await page.waitForSelector('#app:not([hidden])', { timeout: 20000 });
    await wait(1200);
    await dismissConsent();
    await wait(500);
  }

  const prefix = LANG === 'en' ? 'en-' : LANG === 'tr' ? 'tr-' : '';
  const sections = [
    ['overview', 'overview'],
    ['providers', 'providers'],
    ['routing', 'routing'],
    ['limits', 'limits'],
    ['settings', 'settings'],
  ];
  for (const [id, name] of sections) {
    await page.evaluate((s) => {
      const btn = document.querySelector(`#nav button[data-section="${s}"]`);
      if (btn) btn.click();
    }, id);
    await wait(1500);
    await dismissConsent();
    await wait(900);
    await page.screenshot({ path: path.join(OUT, prefix + name + '.png') });
    console.log('çekildi:', prefix + name + '.png');
  }

  // Dar ekran (mobil görünüm)
  await page.setViewportSize({ width: 430, height: 900 });
  await page.evaluate(() => {
    const btn = document.querySelector('#nav button[data-section="overview"]');
    if (btn) btn.click();
  });
  await wait(1200);
  await dismissConsent();
  await wait(800);
  await page.screenshot({ path: path.join(OUT, prefix + 'mobile.png') });
  console.log('çekildi:', prefix + 'mobile.png');

  await browser.close();
})().catch((e) => { console.error(e); process.exit(1); });
