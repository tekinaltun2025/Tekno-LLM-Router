// Gerçek yönetim ekranından ekran görüntüsü alır.
// Kullanım: node shot-admin.cjs <baseUrl> <password> <outDir>
const { chromium } = require(process.env.PW || '/home/tekinaltun/Documents/DijiAsistan/node_modules/playwright-core');
const fs = require('fs');
const path = require('path');

const [, , BASE, PASSWORD, OUT] = process.argv;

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
  // İlk açılış onay penceresini kapat (varsa)
  for (const label of ['Okudum, onaylıyorum', 'I understand']) {
    const btn = page.getByRole('button', { name: label });
    if (await btn.count()) { await btn.first().click(); await wait(1500); break; }
  }
  await wait(800);

  const sections = [
    ['overview', 'genel-bakis'],
    ['providers', 'saglayicilar'],
    ['routing', 'yonlendirme'],
    ['limits', 'limitler'],
    ['settings', 'ayarlar'],
  ];
  for (const [id, name] of sections) {
    await page.evaluate((s) => {
      const btn = document.querySelector(`#nav button[data-section="${s}"]`);
      if (btn) btn.click();
    }, id);
    await wait(2000);
    await page.screenshot({ path: path.join(OUT, name + '.png') });
    console.log('çekildi:', name + '.png');
  }

  // Dar ekran (mobil görünüm)
  await page.setViewportSize({ width: 430, height: 900 });
  await page.evaluate(() => {
    const btn = document.querySelector('#nav button[data-section="overview"]');
    if (btn) btn.click();
  });
  await wait(1500);
  await page.screenshot({ path: path.join(OUT, 'mobil.png') });
  console.log('çekildi: mobil.png');

  await browser.close();
})().catch((e) => { console.error(e); process.exit(1); });
