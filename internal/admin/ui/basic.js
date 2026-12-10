"use strict";
// Basit kip (3.0): kip anahtarı ve tek ekranlık "Pano".
//
// Bu dosya app.js'ten ÖNCE yüklenir; yalnız işlev bildirimleri ve kendi durumunu içerir,
// app.js'teki yardımcılara (h, api, t, toast, openModal, keyEye, stat, areaChart ...) çalışma
// anında erişir. Kip yalnız NE gösterileceğini değiştirir; hiçbir yapılandırmayı sıfırlamaz.
//
// Canlı yenileme (refreshBasic): ekran bir kez kurulur (renderBasic); sonra her yenilemede veri
// çekilir ve her kart yalnız İMZASI (içeriği) değiştiyse yerinde yeniden çizilir (patch). Açık
// anahtar metni (B.revealed), "yeni anahtar" kutusundaki yazı ve açık pencereler bozulmaz.

function isBasic() { return state.uiMode === "basic"; }

// Kip bilgisini gövdeye ve anahtar düğmelerine yansıtır.
function applyMode() {
  document.body.dataset.mode = state.uiMode;
  document.querySelectorAll("#mode-switch button").forEach((b) => {
    b.setAttribute("aria-pressed", b.dataset.mode === state.uiMode ? "true" : "false");
  });
  const ms = document.querySelector("#mode-switch");
  if (ms) ms.setAttribute("aria-label", t("mode_label"));
}

// Kipi kaydedip uygular. target: Gelişmişe geçerken açılacak bölüm ("Gelişmiş'te aç" bağlantıları).
async function setUIMode(mode, target) {
  if (mode !== "basic" && mode !== "advanced") return;
  if (mode === state.uiMode && !target) return;
  if (mode !== state.uiMode) {
    try { await api("/admin/api/settings", "PUT", { ui_mode: mode }); }
    catch (e) { if (e.message !== "login required") toast(e.message, "bad"); return; }
    state.uiMode = mode;
    if (state.me) state.me.ui_mode = mode;
  }
  if (mode === "advanced" && target) state.advSection = target;
  closeModal();
  applyMode();
  await go(mode === "basic" ? "basic" : (target || state.advSection || "overview"));
}
function openInAdvanced(section) { return setUIMode("advanced", section); }

// --- Basit ekranın durumu ------------------------------------------------

const B = {
  root: null, hosts: {}, sig: {}, data: null,
  revealed: {},          // kişi kimliği -> açılmış tam anahtar (yeniden çizimde korunur)
  provErr: {},           // sağlayıcı kimliği -> son açma/kapama hatası
  dailyKind: "requests", // günlük grafik sekmesi (kart yeniden kurulunca korunur)
  quotaAt: 0, running: null, again: false, offline: false, tierBtns: [], themeSel: null
};
const LOCAL_KINDS = ["lmstudio", "claudecode", "custom"];

function bSwitch(opts) {
  const input = h("input", { type: "checkbox", class: "b-sw-in", role: "switch", checked: !!opts.checked, "aria-label": opts.aria || opts.label || "" });
  if (opts.fk) input.dataset.fk = opts.fk;
  if (opts.disabled) input.disabled = true;
  input.addEventListener("change", () => opts.onchange(input));
  const lab = h("label", { class: "b-switch" }, input, h("span", { class: "b-track", "aria-hidden": "true" }),
    opts.label ? h("span", { class: "b-sw-lbl", text: opts.label }) : null);
  return { el: lab, input };
}

function bCopyBtn(text) {
  return h("button", { class: "ghost small", type: "button", text: t("copy"), onclick: async () => {
    try { await navigator.clipboard.writeText(text); toast(t("copied"), "ok"); } catch (_) {}
  } });
}

function bDayLabel(d) {
  const dt = new Date(d + "T00:00:00Z");
  return isNaN(dt) ? d : dt.toLocaleDateString(state.lang === "tr" ? "tr-TR" : "en-US", { day: "2-digit", month: "2-digit" });
}

// Ekranı kurar: kart kapları boş yer tutucudur, veri geldikçe doldurulur.
function buildBasic() {
  B.sig = {}; B.hosts = {}; B.revealed = {}; B.provErr = {}; B.quotaAt = 0; B.offline = false; B.dailyKind = "requests";
  const host = (name, cls) => (B.hosts[name] = h("div", { class: cls || "", "data-b": name }));
  const keysCard = h("div", { class: "card b-card b-keys-card" },
    h("div", { class: "row between b-head" }, h("h3", { text: t("api_keys") }),
      h("button", { class: "small", type: "button", text: t("b_key_add"), onclick: () => newKeyModal() })),
    host("keys", "b-keys"));
  const quotaHead = h("div", { class: "b-quota", "data-b": "quotas" }, h("p", { class: "muted", text: t("loading") }));
  B.hosts.quotas = quotaHead;
  B.root = h("div", { class: "b-root" },
    host("attn", "b-attn"),
    h("section", { class: "b-usage", "aria-label": t("b_usage") },
      host("usagehead", "b-sec-head"),
      h("div", { class: "b-cols b-charts" }, host("daily", "b-slot"), host("monthly", "b-slot")),
      host("tiles", "b-tiles"),
      h("div", { class: "b-cols b-ranks" },
        host("rkModels", "card b-card"), host("rkProv", "card b-card"), host("rkKeys", "card b-card")),
      host("recent", "card b-card b-recent")),
    quotaHead,
    h("div", { class: "b-cols b-duo" }, host("providers", "card b-card"), buildSettings()),
    h("div", { class: "b-strip" }, host("status", "card b-card b-status"), keysCard),
    h("div", { class: "b-footer" }, h("span", { class: "hint", text: t("b_footer") }),
      h("button", { class: "ghost small", type: "button", text: t("b_open_adv"), onclick: () => openInAdvanced("overview") })));
}

// Temel ayarlar kartı: bir kez kurulur, syncSettings değerleri günceller.
function buildSettings() {
  const T = window.LLMRTheme;
  const tierNames = [["ekonomik", "b_tier_ekonomik"], ["dengeli", "b_tier_dengeli"], ["en-iyi", "b_tier_en_iyi"]];
  B.tierBtns = tierNames.map(([id, key]) => {
    const btn = h("button", { type: "button", "aria-pressed": "false", "data-tier": id, text: t(key) });
    btn.addEventListener("click", () => setTier(id));
    return btn;
  });
  const themeIds = (T && T.ids) || ["sinyal", "sinyal-gece", "prizma", "klasik"];
  B.themeSel = h("select", { id: "b-theme", "aria-label": t("b_theme") });
  themeIds.forEach((id) => B.themeSel.appendChild(h("option", { value: id, text: t("theme_" + id.replace("-", "_")) })));
  B.themeSel.value = T ? T.get() : "prizma";
  B.themeSel.addEventListener("change", async () => {
    const ok = await saveTheme(B.themeSel.value);
    if (!ok) B.themeSel.value = T ? T.get() : "prizma";
  });
  const settingRow = (label, control, hint) => h("div", { class: "b-set" },
    h("div", { class: "b-set-l" }, h("strong", { text: label }), hint ? h("p", { class: "hint", text: hint }) : null),
    h("div", { class: "b-set-c" }, control));
  return h("div", { class: "card b-card", "data-b": "settings" },
    h("h3", { text: t("b_settings") }),
    settingRow(t("b_quality"), h("div", { class: "b-seg", role: "group", "aria-label": t("b_quality") }, B.tierBtns), t("b_quality_hint")),
    settingRow(t("b_theme"), B.themeSel),
    settingRow(t("b_backup"), h("button", { class: "ghost", type: "button", text: t("b_backup"), onclick: downloadBackup }), t("backup_hint")),
    settingRow(t("b_password"), h("button", { class: "ghost", type: "button", text: t("b_password"), onclick: passwordModal })));
}

async function renderBasic(silent) {
  const seq = navSeq;
  if (!silent || !B.root || !B.root.isConnected) {
    buildBasic();
    setContentFor(seq, B.root);
    await loadBasic(true);
    return;
  }
  await refreshBasic();
}

// Yenileme: görünürde bir Basit ekran varsa veriyi çeker ve değişen kartları yerinde günceller.
function refreshBasic() {
  if (!B.root || !B.root.isConnected) return Promise.resolve();
  return loadBasic(false).catch(() => {});
}

function loadBasic(strict) {
  if (B.running) { B.again = true; return B.running; }
  B.running = (async () => {
    try {
      do {
        B.again = false;
        const seq = navSeq;
        let d;
        try {
          const [ov, ppl, prov, rt] = await Promise.all([
            api("/admin/api/overview"), api("/admin/api/people"), api("/admin/api/providers"), api("/admin/api/routing")]);
          const modelProv = {};
          (rt.models || []).forEach((m) => { modelProv[m.id] = m.provider; });
          d = { ov, people: ppl.people || [], providers: prov.providers || [], modelProv,
            tier: ((rt.routing || {}).default_tier) || "dengeli" };
          B.offline = false;
        } catch (e) {
          if (e.message === "login required") return;
          if (strict) throw e;
          if (!B.offline && B.data) { B.offline = true; paintStatus(B.data); }
          return;
        }
        if (!B.root || !B.root.isConnected || seq !== navSeq) return;
        B.data = d;
        state.overview = d.ov;
        updateChrome(d.ov);
        paintAll(d);
      } while (B.again);
    } finally { B.running = null; }
  })();
  return B.running;
}

// --- yerinde güncelleme -----------------------------------------------------

function focusKey(host) {
  const a = document.activeElement;
  return a && host.contains(a) && a.dataset && a.dataset.fk ? a.dataset.fk : "";
}
function restoreFocus(host, fk) {
  if (!fk) return;
  const el = host.querySelector('[data-fk="' + String(fk).replace(/"/g, '\\"') + '"]');
  if (el) el.focus();
}
// Kart kabını yalnız imza değiştiyse yeniden çizer. keepWhileFocused: kart içinde odak varsa bu turda dokunma.
function patch(name, sig, build, keepWhileFocused) {
  const host = B.hosts[name];
  if (!host) return;
  const s = JSON.stringify(sig) + "|" + state.lang;
  if (B.sig[name] === s) return;
  if (keepWhileFocused && host.contains(document.activeElement)) return;
  B.sig[name] = s;
  const fk = focusKey(host);
  const nodes = [].concat(build()).filter(Boolean);
  host.replaceChildren(...nodes);
  host.hidden = !nodes.length;
  restoreFocus(host, fk);
}

function paintAll(d) {
  paintAttention(d);
  paintStatus(d);
  paintKeys(d);
  paintUsage(d);
  paintProviders(d);
  syncSettings(d);
  const host = B.hosts.quotas;
  const now = Date.now();
  if (!B.quotaAt || (now - B.quotaAt > 60000 && !host.contains(document.activeElement))) {
    B.quotaAt = now;
    renderQuotaCard(host, { basic: true }).catch((e) => host.replaceChildren(h("div", { class: "empty", text: e.message })));
  }
}

// Sağlayıcı kimlikleri kümesi: bir modeli geçici olarak devre dışı (üst üste hata soğuması) olanlar.
// Model kimliği "sağlayıcı/model" biçimindedir ama ön ek sağlayıcı kimliğiyle aynı olmak zorunda değil
// (özel sağlayıcıda ad kısaltılır); bu yüzden /routing'in model listesinden eşlenir.
function providerProblems(d) {
  const set = new Set();
  const nowMs = Date.now();
  (d.ov.health || []).forEach((x) => {
    const until = x.disabled_until ? Date.parse(x.disabled_until) : 0;
    if (until > nowMs) set.add(d.modelProv[x.model_id] || String(x.model_id || "").split("/")[0]);
  });
  return set;
}
function providerState(pv, problems) {
  const p = pv.provider;
  const noKey = p.auth_style === "none";
  if (!p.enabled) return { id: "off", cls: "", label: t("disabled") };
  if (!noKey && !pv.key_present) return { id: "nokey", cls: "warn", label: t("b_prov_nokey") };
  if (problems.has(p.id)) return { id: "problem", cls: "bad", label: t("b_prov_problem") };
  return { id: "ready", cls: "ok", label: t("b_prov_ready") };
}
function configuredProviders(d) { return d.providers.filter(providerIsConfigured); }

// --- 1. dikkat satırları ---------------------------------------------------

function paintAttention(d) {
  const items = [];
  const problems = providerProblems(d);
  if (d.ov.sharing_error) items.push({ cls: "bad", text: t("sharing_failed") + ": " + d.ov.sharing_error });
  const month = d.ov.month || {};
  const ready = configuredProviders(d).filter((pv) => providerState(pv, new Set()).id === "ready");
  // Anahtar isteyen bir sağlayıcı hazırsa ya da yerel bir sağlayıcıdan bu ay başarılı yanıt geldiyse "çalışan sağlayıcı var" sayılır.
  const usable = ready.some((pv) => !LOCAL_KINDS.includes(pv.provider.kind)) || (ready.length > 0 && (month.ok || 0) > 0);
  if (!usable) items.push({ cls: "warn", text: t("b_att_no_provider"), act: { label: t("b_att_add_key"), fn: () => addKeyModal() } });
  if (problems.size) {
    const names = [...problems].map((id) => { const pv = d.providers.find((x) => x.provider.id === id); return pv ? pv.provider.name : id; });
    items.push({ cls: "warn", text: t("b_att_health") + ": " + names.slice(0, 4).join(", ") + (names.length > 4 ? "…" : ""),
      act: { label: t("b_open_adv"), fn: () => openInAdvanced("providers") } });
  }
  patch("attn", items.map((x) => [x.cls, x.text]), () => items.map((x) =>
    h("div", { class: "b-attn-item " + x.cls, role: "status" },
      h("span", { class: "b-attn-text", text: x.text }),
      x.act ? h("button", { class: "ghost small", type: "button", text: x.act.label, onclick: x.act.fn }) : null)));
}

// --- 2. durum -------------------------------------------------------------

function paintStatus(d) {
  const ov = d.ov, urls = ov.urls || {}, sh = ov.sharing || {};
  const mode = sh.mode || "off";
  const on = mode !== "off";
  const net = urls.public_api || urls.lan_api || "";
  const local = urls.local_api || (state.me.api_base + "/v1");
  patch("status", { mode, net, local, v: state.me.version, offline: B.offline, err: !!ov.sharing_error }, () => {
    const addr = (label, url) => h("div", { class: "b-addr" },
      h("span", { class: "b-addr-l", text: label }),
      h("span", { class: "mono b-addr-v", text: url }),
      bCopyBtn(url));
    const addrs = [];
    if (on && net) addrs.push(addr(urls.public_api ? t("b_addr_public") : t("b_addr_lan"), net));
    addrs.push(addr(t("b_addr_local"), local));
    const sw = bSwitch({ checked: on, label: t("b_sharing"), fk: "share", onchange: (input) => toggleSharing(input) });
    const lamp = h("span", { class: "b-state " + (B.offline ? "bad" : "ok") },
      h("i", { class: "b-lamp", "aria-hidden": "true" }),
      B.offline ? t("b_offline") : t("b_running") + " · v" + state.me.version);
    return [
      h("div", { class: "row between b-head" }, h("h3", { text: t("b_status") }), lamp),
      h("div", { class: "b-addrs" }, addrs),
      h("div", { class: "b-share-row" }, sw.el,
        h("span", { class: "hint", text: mode === "internet" ? t("b_internet_state") : on ? t("b_net_hint") : t("b_local_only_hint") }))
    ];
  });
}

async function toggleSharing(input) {
  const want = input.checked;
  const actual = () => (((B.data || {}).ov || {}).sharing || {}).mode !== "off";
  input.disabled = true;
  try {
    if (want) {
      // quickShare pencereyi açar (adres + master anahtar) ve hata olursa kendisi bildirir.
      await quickShare("", false);
    } else {
      if (!confirm(t("b_sharing_off_confirm"))) { input.checked = true; return; }
      await api("/admin/api/sharing/off", "POST", {});
      toast(t("ok"), "ok");
    }
  } catch (e) { if (e.message !== "login required") toast(e.message, "bad"); }
  finally {
    await refreshBasic();
    input.checked = actual();
    input.disabled = false;
  }
}

// --- 3. API anahtarları -----------------------------------------------------

function paintKeys(d) {
  const people = d.people.slice().sort((a, b) => (b.id === "master") - (a.id === "master"));
  // Anahtarı değişen (ör. master yenilendi) ya da silinen kişinin açık metni atılır.
  Object.keys(B.revealed).forEach((id) => {
    const p = people.find((x) => x.id === id);
    if (!p || !B.revealed[id].startsWith(p.key_prefix)) delete B.revealed[id];
  });
  const sig = people.map((p) => [p.id, p.name, p.key_prefix, !!p.disabled, !!p.key_stored, p.expires_at, p.last_used]);
  patch("keys", sig, () => {
    if (!people.length) return [h("div", { class: "empty", text: t("no_api_keys") })];
    return people.map((p) => keyRow(p));
  });
}

function keyRow(p) {
  const master = p.id === "master";
  const expired = hasTime(p.expires_at) && new Date(p.expires_at) < new Date();
  const eye = keyEye(p.key_prefix, personKeyFetcher(p.id), {
    stored: p.key_stored, initial: B.revealed[p.id],
    onChange: (k) => { if (k) B.revealed[p.id] = k; else delete B.revealed[p.id]; }
  });
  const acts = h("div", { class: "b-key-acts" });
  if (master) {
    acts.appendChild(h("button", { class: "ghost small", type: "button", text: t("b_reset"), "data-fk": "reset-" + p.id, onclick: () => resetMaster() }));
  } else {
    const sw = bSwitch({ checked: !p.disabled, aria: t("b_key_active") + ": " + p.name, fk: "sw-" + p.id, onchange: async (input) => {
      try {
        const r = await api("/admin/api/people/" + encodeURIComponent(p.id) + "/enabled", "POST", { enabled: input.checked });
        if (r && r.warning) toast(r.warning, "bad"); else toast(t("ok"), "ok");
      } catch (e) { input.checked = !input.checked; if (e.message !== "login required") toast(e.message, "bad"); }
      await refreshBasic();
    } });
    acts.appendChild(sw.el);
    acts.appendChild(h("button", { class: "ghost small b-del", type: "button", text: t("key_delete"), "data-fk": "del-" + p.id,
      "aria-label": t("key_delete") + ": " + p.name, onclick: () => deleteApiKey(p.id) }));
  }
  return h("div", { class: "b-key" + (p.disabled ? " is-paused" : "") },
    h("div", { class: "b-key-name" },
      h("strong", { class: "b-key-n", text: p.name }),
      master ? tag(t("master_tag"), "info") : null,
      p.disabled && !master ? tag(t("paused"), "warn") : null,
      expired ? tag(t("expired"), "bad") : null),
    h("div", { class: "b-key-val" }, eye),
    h("div", { class: "b-key-meta hint", text: p.last_used && hasTime(p.last_used) ? t("last_used") + ": " + when(p.last_used) : t("b_key_never") }),
    acts);
}

// "Yeni anahtar" penceresi: ad kutusu + Oluştur. Pencere içerikten bağımsızdır (sessiz yenileme dokunmaz).
function newKeyModal() {
  const used = new Set(((B.data || {}).people || []).map((p) => p.name));
  let n = 1;
  while (used.has("API " + n)) n += 1;
  const input = h("input", { type: "text", id: "b-key-name", maxlength: "64", autocomplete: "off", value: "API " + n, "aria-label": t("b_key_name") });
  const save = h("button", { type: "submit", text: t("b_key_create") });
  const form = h("form", { class: "stack b-create", onsubmit: async (e) => {
    e.preventDefault();
    const name = input.value.trim();
    if (!name) { toast(t("b_key_name_required"), "bad"); input.focus(); return; }
    save.disabled = true;
    try {
      const r = await api("/admin/api/people", "POST", { name, kind: "app", rate_limit_per_min: 60, max_concurrency: 4 });
      openModal(t("b_key_new") + ": " + name, keyReveal(r.api_key));
      await refreshBasic();
    } catch (err) { save.disabled = false; if (err.message !== "login required") toast(err.message, "bad"); }
  } },
    h("div", { class: "field" }, h("label", { for: "b-key-name", text: t("b_key_name") }), input),
    h("p", { class: "hint", text: t("b_key_create_note") }),
    h("div", { class: "row end" }, h("button", { class: "ghost", type: "button", text: t("close"), onclick: closeModal }), save));
  openModal(t("b_key_new"), form);
  input.focus(); input.select();
}

// --- 4. kullanım ------------------------------------------------------------

function bMonthLabel(m) {
  const dt = new Date(m + "-01T00:00:00Z");
  return isNaN(dt) ? m : dt.toLocaleDateString(state.lang === "tr" ? "tr-TR" : "en-US", { month: "short", year: "2-digit" });
}
function bTimeLabel(ts) {
  const d = new Date(ts);
  if (isNaN(d)) return "—";
  const loc = state.lang === "tr" ? "tr-TR" : "en-US";
  const sameDay = d.toDateString() === new Date().toDateString();
  return sameDay ? d.toLocaleTimeString(loc, { hour: "2-digit", minute: "2-digit", second: "2-digit" })
    : d.toLocaleDateString(loc, { day: "2-digit", month: "2-digit" }) + " " + d.toLocaleTimeString(loc, { hour: "2-digit", minute: "2-digit" });
}
const bTokens = (u) => (u ? (u.input_tokens || 0) + (u.output_tokens || 0) + (u.cache_write_tokens || 0) + (u.cache_read_tokens || 0) : 0);

// Kullanım: sekiz kutu, iki grafik, üç sıralama, son istekler. Her parça kendi imzasıyla yerinde güncellenir.
function paintUsage(d) {
  const ov = d.ov, today = ov.today || {}, month = ov.month || {};
  const daily = ov.daily_series || [], monthly = ov.monthly_series || [];
  const last14 = daily.slice(-14);
  const quiet = !(today.requests > 0) && !(month.requests > 0);

  patch("usagehead", { quiet }, () => [
    h("h3", { class: "b-sec-title", text: t("b_usage") }),
    quiet ? h("span", { class: "hint", text: t("b_usage_empty") }) : null]);

  patch("tiles", { today, month, last14, cr: ov.cache_ratio, cs: ov.cache_samples, p: ov.people, pp: ov.people_paused, pt: ov.people_total }, () => {
    const okRate = today.requests ? (today.ok / today.requests * 100).toFixed(1) + "%" : "—";
    return [
      stat(t("today") + " " + t("requests"), num0(today.requests), t("completed") + ": " + num0(today.ok), sparkline(last14.map((x) => x.requests))),
      stat(t("today") + " " + t("tokens"), num0(today.tokens), "cache read: " + num0(today.cache_read_tokens), sparkline(last14.map((x) => x.tokens))),
      stat(t("success_rate"), okRate, t("error") + ": " + num0(today.errors), sparkline(last14.map((x) => x.errors))),
      stat(t("avg"), dur(today.avg_duration_ms), t("completed") + ": " + num0(today.ok)),
      stat(t("cache"), pct(ov.cache_ratio), num0(ov.cache_samples) + " " + t("requests")),
      stat(t("month") + " " + t("requests"), num0(month.requests), t("error") + ": " + num0(month.errors)),
      stat(t("month") + " " + t("tokens"), num0(month.tokens), "cache read: " + num0(month.cache_read_tokens)),
      stat(t("b_active_keys"), num0(ov.people), t("paused") + ": " + num0(ov.people_paused))
    ];
  });

  patch("daily", { daily }, () => [seriesCard(t("chart_daily"), t("chart_daily_hint"), daily, bDayLabel,
    { kind: B.dailyKind, onKind: (k) => { B.dailyKind = k; } })], true);
  patch("monthly", { monthly }, () => [h("div", { class: "card chart-card" },
    h("h3", { text: t("chart_monthly") }),
    h("p", { class: "hint", text: t("chart_monthly_hint") }),
    barChart({ data: monthly.map((m) => ({ label: bMonthLabel(m.day), value: m.requests || 0 })) }))]);

  // Sıralamalar: istek sayısına göre çoktan aza; yüzde = toplam isteğe oranı.
  const byReq = (a, b) => (b.requests || 0) - (a.requests || 0);
  const models = (ov.models_month || []).slice().sort(byReq).slice(0, 6);
  const provs = (ov.providers_month || []).slice().sort(byReq).slice(0, 6);
  patch("rkModels", { models, m: month.requests }, () => [h("h3", { text: t("b_top_models") }),
    rankList(models.map((r) => ({ label: r.key, value: r.requests })), { limit: 6, total: month.requests })]);
  patch("rkProv", { provs, m: month.requests }, () => [h("h3", { text: t("b_usage_providers") }),
    rankList(provs.map((r) => ({ label: r.key, value: r.requests })), { limit: 6, total: month.requests })]);
  const keyRows = d.people.map((p) => ({ name: p.name, req: (p.usage || {}).requests_day || 0, tok: (p.usage || {}).tokens_day || 0 }))
    .filter((r) => r.req > 0).sort((a, b) => b.req - a.req).slice(0, 6);
  const keyTotal = Math.max(today.requests || 0, keyRows.reduce((a, r) => a + r.req, 0));
  patch("rkKeys", { keyRows, keyTotal }, () => [h("h3", { text: t("b_usage_keys") }),
    keyRows.length ? rankList(keyRows.map((r) => ({ label: r.name, value: r.req, extra: num0(r.tok) + " " + t("tokens").toLowerCase() })), { limit: 6, total: keyTotal })
      : h("div", { class: "empty", text: t("b_usage_keys_empty") })]);

  const recent = (ov.recent || []).slice(0, 8);
  patch("recent", recent.map((r) => [r.id, r.ts, r.status, r.person_name, r.model, bTokens(r.usage), r.duration_ms]), () => {
    const row = (r) => {
      const open = () => openRequest(r.id).catch((e) => toast(e.message, "bad"));
      const tr = h("tr", { class: "clickable", tabindex: "0", role: "button", "aria-label": t("nav_requests") + ": " + (r.model || "") });
      tr.addEventListener("click", open);
      tr.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); open(); } });
      tr.append(
        h("td", { class: "c-time", text: bTimeLabel(r.ts) }),
        h("td", { class: "c-status" }, statusTag(r.status)),
        h("td", { class: "c-person", text: r.person_name || "owner", title: r.person_name || "owner" }),
        h("td", { class: "c-model mono", text: r.model || "", title: r.model || "" }),
        h("td", { class: "c-tok", text: num0(bTokens(r.usage)) }),
        h("td", { class: "c-dur", text: dur(r.duration_ms) }));
      return tr;
    };
    return [
      h("div", { class: "row between b-head" }, h("h3", { text: t("b_recent") }),
        h("button", { class: "ghost small", type: "button", text: t("b_recent_all"), onclick: () => openInAdvanced("requests") })),
      recent.length ? h("table", { class: "b-rtable" },
        h("thead", {}, h("tr", {}, [["c-time", "time"], ["c-status", "status"], ["c-person", "person"], ["c-model", "model"], ["c-tok", "tokens"], ["c-dur", "duration"]]
          .map(([c, k]) => h("th", { class: c, text: t(k) })))),
        h("tbody", {}, recent.map(row))) : h("div", { class: "empty", text: t("no_data") })
    ];
  });
}

// --- 6. sağlayıcılar ----------------------------------------------------------

function paintProviders(d) {
  const problems = providerProblems(d);
  const list = configuredProviders(d);
  const sig = list.map((pv) => [pv.provider.id, pv.provider.name, pv.provider.enabled, pv.key_present, providerState(pv, problems).id, B.provErr[pv.provider.id] || ""]);
  patch("providers", sig, () => {
    const rows = list.map((pv) => {
      const p = pv.provider;
      const st = providerState(pv, problems);
      const err = B.provErr[p.id];
      const sw = bSwitch({ checked: p.enabled, aria: t("b_prov_switch") + ": " + p.name, fk: "prov-" + p.id, onchange: (input) => toggleProvider(p.id, input) });
      return h("div", { class: "b-prov" },
        h("div", { class: "b-prov-main" },
          h("strong", { class: "b-prov-n", text: p.name }),
          tag(st.label, st.cls),
          sw.el),
        err ? h("div", { class: "b-prov-err" }, h("span", { class: "hint bad", role: "alert", text: err }),
          h("button", { class: "ghost small", type: "button", text: t("b_open_adv"), onclick: () => openInAdvanced("providers") })) : null);
    });
    return [
      h("div", { class: "row between" }, h("h3", { text: t("nav_providers") }),
        h("button", { type: "button", text: t("b_prov_add_key"), onclick: () => addKeyModal() })),
      rows.length ? h("div", { class: "b-provs" }, rows) : h("div", { class: "empty", text: t("b_prov_none") }),
      h("div", { class: "b-more" }, h("button", { class: "ghost small", type: "button", text: t("b_prov_more"), onclick: () => openInAdvanced("providers") }))
    ];
  });
}

// Sağlayıcıyı açar/kapatır; providerCard'ın "Etkin" kutusuyla aynı kural: güncel listeyi çekip
// yalnız `enabled` alanını değiştirir. Özel sağlayıcıyı açarken önce adres sınanıp onaylanır.
async function toggleProvider(id, input) {
  const want = input.checked;
  input.disabled = true;
  try {
    const data = await api("/admin/api/providers");
    const all = (data.providers || []).map((x) => x.provider);
    const p = all.find((x) => x.id === id);
    if (!p) throw new Error("provider not found");
    if (want && p.kind === "custom") {
      await api("/admin/api/providers/" + encodeURIComponent(id) + "/test", "POST", { base_url: p.base_url, allow_private: p.allow_private });
    }
    p.enabled = want;
    await api("/admin/api/providers", "PUT", { providers: all });
    delete B.provErr[id];
    toast(t("ok"), "ok");
  } catch (e) {
    if (e.message === "login required") return;
    B.provErr[id] = e.message;
    input.checked = !want;
    toast(e.message, "bad");
  } finally {
    input.disabled = false;
    await refreshBasic();
    // imza hata metniyle değişir; yine de kutuyu gerçek duruma getir
    const pv = ((B.data || {}).providers || []).find((x) => x.provider.id === id);
    if (pv && document.body.contains(input)) input.checked = !!pv.provider.enabled;
  }
}

// "Anahtar ekle": anahtar isteyen, henüz eklenmemiş yerleşik sağlayıcılardan biri.
function addKeyModal() {
  const cands = ((B.data || {}).providers || []).filter((pv) =>
    !providerIsConfigured(pv) && !LOCAL_KINDS.includes(pv.provider.kind) && pv.provider.auth_style !== "none");
  if (!cands.length) {
    openModal(t("b_addkey_title"), h("div", { class: "stack" }, h("p", { class: "hint", text: t("b_addkey_none") }),
      h("div", { class: "row end" }, h("button", { class: "ghost", type: "button", text: t("b_prov_more"), onclick: () => openInAdvanced("providers") }))));
    return;
  }
  const sel = h("select", { id: "b-add-prov", "aria-label": t("b_addkey_provider") });
  cands.forEach((pv) => sel.appendChild(h("option", { value: pv.provider.id, text: pv.provider.name })));
  const key = h("input", { type: "password", id: "b-add-key", autocomplete: "off", spellcheck: "false", "aria-label": t("b_addkey_key") });
  const eye = h("button", { class: "ghost small", type: "button", text: t("b_show"), "aria-pressed": "false", onclick: () => {
    const show = key.type === "password";
    key.type = show ? "text" : "password";
    eye.textContent = show ? t("b_hide") : t("b_show");
    eye.setAttribute("aria-pressed", show ? "true" : "false");
  } });
  const result = h("p", { class: "hint", role: "status" });
  const save = h("button", { type: "submit", text: t("b_addkey_save") });
  const form = h("form", { class: "stack", onsubmit: async (e) => {
    e.preventDefault();
    const id = sel.value, k = key.value.trim();
    if (!k) { result.className = "hint bad"; result.textContent = t("b_addkey_required"); key.focus(); return; }
    save.disabled = true; result.className = "hint"; result.textContent = t("b_addkey_working");
    let saved = false;
    try {
      await api("/admin/api/providers/" + encodeURIComponent(id) + "/key", "POST", { api_key: k });
      saved = true;
      key.value = "";
      const data = await api("/admin/api/providers");
      const all = (data.providers || []).map((x) => x.provider);
      const p = all.find((x) => x.id === id);
      if (p && !p.enabled) { p.enabled = true; await api("/admin/api/providers", "PUT", { providers: all }); }
      const r = await api("/admin/api/providers/" + encodeURIComponent(id) + "/test", "POST", {});
      result.className = "hint ok";
      result.textContent = t("b_addkey_ok") + " · " + (r.latency_ms || 0) + " ms";
      sel.remove(sel.selectedIndex);
    } catch (err) {
      if (err.message === "login required") return;
      result.className = "hint bad";
      result.textContent = (saved ? t("b_addkey_testfail") + ": " : "") + err.message;
    } finally { save.disabled = false; await refreshBasic(); }
  } },
    h("p", { class: "hint", text: t("b_addkey_hint") }),
    h("div", { class: "field" }, h("label", { for: "b-add-prov", text: t("b_addkey_provider") }), sel),
    h("div", { class: "field" }, h("label", { for: "b-add-key", text: t("b_addkey_key") }), h("div", { class: "keyrow" }, h("div", { style: "flex:1" }, key), eye)),
    result,
    h("div", { class: "row end" }, h("button", { class: "ghost", type: "button", text: t("close"), onclick: closeModal }), save));
  openModal(t("b_addkey_title"), form);
  sel.focus();
}

// --- 7. temel ayarlar ---------------------------------------------------------

function syncSettings(d) {
  B.tierBtns.forEach((b) => b.setAttribute("aria-pressed", b.dataset.tier === d.tier ? "true" : "false"));
  const T = window.LLMRTheme;
  if (T && B.themeSel && document.activeElement !== B.themeSel) B.themeSel.value = T.get();
}

async function setTier(id) {
  const prev = (B.tierBtns.find((b) => b.getAttribute("aria-pressed") === "true") || {}).dataset;
  B.tierBtns.forEach((b) => b.setAttribute("aria-pressed", b.dataset.tier === id ? "true" : "false"));
  try {
    await api("/admin/api/routing/default-tier", "PUT", { tier: id });
    if (B.data) B.data.tier = id;
    toast(t("ok"), "ok");
  } catch (e) {
    const back = prev ? prev.tier : (B.data || {}).tier;
    B.tierBtns.forEach((b) => b.setAttribute("aria-pressed", b.dataset.tier === back ? "true" : "false"));
    if (e.message !== "login required") toast(e.message, "bad");
  }
}

function passwordModal() {
  const cur = h("input", { type: "password", id: "b-pw-cur", autocomplete: "current-password", required: "" });
  const nw = h("input", { type: "password", id: "b-pw-new", autocomplete: "new-password", required: "" });
  const rep = h("input", { type: "password", id: "b-pw-rep", autocomplete: "new-password", required: "" });
  const err = h("p", { class: "error", role: "alert" });
  const save = h("button", { type: "submit", text: t("save") });
  const form = h("form", { class: "stack", onsubmit: async (e) => {
    e.preventDefault();
    err.textContent = "";
    if (nw.value !== rep.value) { err.textContent = t("b_pw_mismatch"); rep.focus(); return; }
    if ([...nw.value].length < 12) { err.textContent = t("b_pw_short"); nw.focus(); return; }
    if (nw.value === cur.value) { err.textContent = t("b_pw_same"); nw.focus(); return; }
    save.disabled = true;
    try {
      await api("/admin/api/password", "POST", { current: cur.value, new: nw.value });
      closeModal();
      toast(t("b_pw_done"), "ok");
    } catch (ex) {
      const m = ex.message || "";
      if (ex.status === 429) err.textContent = t("b_pw_throttled") + (ex.data && ex.data.retry_after ? ": " + ex.data.retry_after : "");
      else if (/wrong password/i.test(m)) { err.textContent = t("b_pw_wrong"); cur.focus(); }
      else if (/at least 12/i.test(m)) err.textContent = t("b_pw_short");
      else if (/differ/i.test(m)) err.textContent = t("b_pw_same");
      else if (m !== "login required") err.textContent = m;
    } finally { save.disabled = false; }
  } },
    h("div", { class: "field" }, h("label", { for: "b-pw-cur", text: t("b_pw_current") }), cur),
    h("div", { class: "field" }, h("label", { for: "b-pw-new", text: t("b_pw_new") }), nw, h("span", { class: "hint", text: t("b_pw_hint") })),
    h("div", { class: "field" }, h("label", { for: "b-pw-rep", text: t("b_pw_repeat") }), rep),
    err,
    h("div", { class: "row end" }, h("button", { class: "ghost", type: "button", text: t("close"), onclick: closeModal }), save));
  openModal(t("b_password"), form);
  cur.focus();
}
