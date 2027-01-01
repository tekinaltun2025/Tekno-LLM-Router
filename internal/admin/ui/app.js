"use strict";

const state = {
  me: null, cfg: null, csrf: "", lang: "tr", section: "overview",
  overview: null, providers: [], models: [], routing: null, people: [],
  invites: null, freebies: null, share: null, providerMoreOpen: false,
  providerOpen: {}, addProviderOpen: false, selectedRoute: "", routingAdvancedOpen: false,
  autoDiscoverTried: new Set(), discoverInfo: {}, providerTreeOpen: {}, checkTimer: null,
  uiMode: "basic", advSection: "overview"
};

const $ = (sel) => document.querySelector(sel);

function t(key) {
  const d = (window.I18N && window.I18N[state.lang]) || {};
  return d[key] || (window.I18N && window.I18N.tr[key]) || key;
}

function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === undefined || v === null) continue;
      if (k === "class") el.className = v;
      else if (k === "text") el.textContent = v;
      else if (k === "value") el.value = v;
      else if (k === "checked") el.checked = !!v;
      else if (k === "selected" || k === "disabled" || k === "readonly" || k === "multiple" || k === "hidden") { if (v) el.setAttribute(k, ""); }
      else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
      else el.setAttribute(k, v);
    }
  }
  for (const c of children.flat()) {
    if (c === null || c === undefined || c === false) continue;
    el.appendChild(typeof c === "string" || typeof c === "number" ? document.createTextNode(String(c)) : c);
  }
  return el;
}

function clear(el) { while (el.firstChild) el.removeChild(el.firstChild); }
// Binlik ayraç: TR'de nokta, EN'de virgül. Sayı olmayan değerler ("—", "%")
// olduğu gibi kalır.
function num(v) {
  if (v === null || v === undefined || v === "") return "—";
  const n = Number(v);
  if (!Number.isFinite(n)) return String(v);
  return n.toLocaleString(state.lang === "tr" ? "tr-TR" : "en-US");
}
function num0(v) { return num(Math.round(Number(v) || 0)); }
function pct(v) { return (Number(v || 0) * 100).toFixed(1) + "%"; }
// Go'nun sıfır zamanı ("0001-01-01…") dolu görünür; gerçek bir zaman sayılmaz.
function hasTime(v) { if (!v) return false; const d = new Date(v); return !isNaN(d) && d.getFullYear() > 1970; }
// ISO (UTC) zamanı datetime-local alanı için YEREL saate çevirir.
function localDT(v) {
  const d = v ? new Date(v) : null;
  if (!d || isNaN(d)) return "";
  const p = (n) => String(n).padStart(2, "0");
  return d.getFullYear() + "-" + p(d.getMonth() + 1) + "-" + p(d.getDate()) + "T" + p(d.getHours()) + ":" + p(d.getMinutes());
}
function when(v) { if (!v) return "—"; const d = new Date(v); if (isNaN(d)) return String(v); if (!hasTime(v)) return "—"; return d.toLocaleString(state.lang === "tr" ? "tr-TR" : "en-US"); }
function dur(v) { return v ? (v >= 1000 ? (v / 1000).toFixed(1) + "s" : Math.round(v) + "ms") : "—"; }
function safeURL(u) { try { const x = new URL(u); return (x.protocol === "https:" || x.protocol === "http:") ? u : "#"; } catch (_) { return "#"; } }
function tag(text, cls) { return h("span", { class: "tag " + (cls || ""), text }); }
// Ücretli abonelik: sağlayıcıda işaretlenmiş ya da yapısı gereği abonelik (Claude Code köprüsü).
// Ücret türü seçilmişse o geçerlidir.
function isSubscription(p) { return !!(p && (p.billing ? p.billing === "subscription" : p.subscription || p.kind === "claudecode")); }
// Sağlayıcı rozeti: seçili ücret türü, yoksa eski "ücretli abonelik" etiketi.
function billingTag(p) {
  if (p.billing) return tag(t("billing_" + p.billing), p.billing === "free" ? "ok" : "info");
  return isSubscription(p) ? tag(t("price_free_sub"), "info") : null;
}
// Sunucudaki router.isLocal ile aynı: LM Studio ya da adresi yerel/özel ağda olan sağlayıcı.
function isLocalProvider(p) {
  if (p.kind === "claudecode") return false;
  if (p.kind === "lmstudio") return true;
  const raw = String(p.base_url || "").trim();
  if (!raw) return false;
  let host;
  try { host = new URL(raw.includes("://") ? raw : "http://" + raw).hostname.replace(/\.$/, ""); } catch (_) { return false; }
  return host === "localhost" || host.endsWith(".localhost") || host === "[::1]" || /^\[f[cd]/.test(host) ||
    /^(127|10|192\.168|172\.(1[6-9]|2\d|3[01]))(\.\d+)+$/.test(host);
}
// Sunucudaki router.CostClass ile aynı sıra: modelin isteği neyle ödediği.
function costClass(m, p) {
  const price = m.price || {};
  const zero = !(price.input_per_mtok > 0) && !(price.output_per_mtok > 0);
  if (isLocalProvider(p)) return "local";
  if (m.free) return "free";
  if (isSubscription(p)) return "subscription";
  if (p.billing === "free") return "free";
  if (p.billing === "credit") return zero && /(:|\/|-)free$/.test(String(m.upstream_id || m.id).toLowerCase()) ? "free" : "credit";
  return p.free_tier || zero ? "free" : "credit";
}
// Beklemedeki model: router "disabled_until" zamanına kadar atlar (Go'nun sıfır zamanı geçmişte kalır).
function isParked(x) { return !!(x && x.disabled_until && Date.parse(x.disabled_until) > Date.now()); }
function parkedUntil(v) { return t("parked_until").replace("{t}", when(v)); }
function parkReason(x) {
  const m = /^(quota|balance|rate): /.exec(x.last_error || "");
  return m ? t("park_" + m[1]) : x.last_error || "";
}
// Sağlık kartı (Genel bakış ve Ayarlar). Temizleme sonrası yalnız bu kart yenilenir; sayfadaki diğer girişler korunur.
// limit verilirse (Genel bakış) yalnız en yeni sorunlu kayıtlar listelenir; verilmezse (Ayarlar) hepsi.
function healthCard(data, formatFails, limit) {
  const rows = data.health || [];
  const problems = limit ? rows.filter((x) => x.consecutive_failures > 0 || isParked(x))
    .sort((a, b) => (Date.parse(b.updated_at) || 0) - (Date.parse(a.updated_at) || 0)) : rows;
  const shown = limit ? problems.slice(0, limit) : rows;
  const clearPark = async (model) => {
    try {
      await api("/admin/api/health" + (model ? "?model=" + encodeURIComponent(model) : ""), "DELETE");
      toast(t("ok"), "ok");
      const fresh = await api("/admin/api/health");
      card.replaceWith(healthCard(Object.assign({}, data, { health: fresh.health }), formatFails, limit)); // kartın ilk biçimi korunur
    } catch (e) { toast(e.message, "bad"); }
  };
  const cells = shown.map((x) => {
    const parked = isParked(x);
    return [x.model_id, formatFails ? formatFails(x.consecutive_failures) : x.consecutive_failures,
      parked ? h("div", {}, tag(t("parked"), "warn"), " " + parkedUntil(x.disabled_until)) : x.disabled_until ? when(x.disabled_until) : "—",
      parked ? h("span", { title: x.last_error, text: parkReason(x) }) : x.last_error,
      parked ? h("button", { class: "ghost small", text: t("park_clear"), onclick: () => clearPark(x.model_id) }) : ""];
  });
  const stale = data.stale_prices || [];
  const card = h("div", { class: "card" },
    h("h3", { text: t("health") + (shown.length < problems.length ? " (" + shown.length + "/" + problems.length + ")" : "") }),
    rows.some(isParked) ? h("div", { class: "row end" }, h("button", { class: "ghost small", text: t("park_clear_all"),
      onclick: () => { if (confirm(t("park_clear_all_confirm"))) clearPark(""); } })) : null,
    simpleTable([t("model"), "Fail", t("disabled_until"), t("last_error"), ""], cells),
    stale.length ? h("div", { style: "margin-top:10px" }, h("h4", { text: t("stale_price") }), h("ul", {}, stale.map((s) => h("li", { text: s.id + " · " + s.verified_at })))) : null);
  return card;
}

window.addEventListener("beforeunload", (e) => { if (state.routeDraft || state.routeRefs) { e.preventDefault(); e.returnValue = ""; } });

let toastTimer = null;
function toast(msg, kind) {
  const el = $("#toast");
  el.textContent = msg;
  el.className = "toast " + (kind || "");
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, 5000);
}

async function api(path, method, body) {
  const opts = { method: method || "GET", headers: {}, credentials: "same-origin" };
  if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  if (method && method !== "GET" && state.csrf) opts.headers["X-Admin-CSRF"] = state.csrf;
  const res = await fetch(path, opts);
  let data = null;
  const txt = await res.text();
  if (txt) { try { data = JSON.parse(txt); } catch (_) { data = { raw: txt }; } }
  // /login ve /password'te 401 "yanlış parola" demektir; oturum düşmesi sayılmaz.
  if (res.status === 401 && !path.endsWith("/login") && !path.endsWith("/password")) {
    showLogin();
    throw new Error("login required");
  }
  if (!res.ok) {
    const msg = (data && (data.error || data.message)) || res.statusText || t("error_generic");
    const err = new Error(typeof msg === "string" ? msg : JSON.stringify(msg));
    err.status = res.status; err.data = data;
    throw err;
  }
  return data;
}

function applyStaticI18n() {
  document.documentElement.lang = state.lang;
  const lt = document.querySelector("#lang-toggle");
  if (lt) lt.textContent = state.lang === "tr" ? "EN" : "TR";
  document.querySelectorAll("[data-i18n]").forEach((el) => { el.textContent = t(el.dataset.i18n); });
  const ms = document.querySelector("#mode-switch");
  if (ms) ms.setAttribute("aria-label", t("mode_label"));
}

// Giriş ekranı; yönetim parolası henüz belirlenmemişse (ilk kurulum) parola belirleme formu.
async function showLogin() {
  $("#app").hidden = true;
  $("#login").hidden = false;
  let setup = false;
  try {
    const r = await fetch("/admin/api/setup");
    if (r.ok) setup = !!(await r.json()).required;
  } catch (_) { /* durum okunamazsa giriş formu görünür */ }
  $("#login-form").hidden = setup;
  $("#setup-form").hidden = !setup;
  (setup ? $("#setup-pw") : $("#password")).focus();
}
function showApp() {
  $("#login").hidden = true;
  $("#app").hidden = false;
}

async function boot() {
  applyStaticI18n();
  try {
    state.me = await api("/admin/api/me");
  } catch (_) { showLogin(); return; }
  state.csrf = state.me.csrf;
  state.lang = state.me.language || "tr";
  // Sunucudaki tema kazanır (başka tarayıcıda seçilmiş olabilir).
  if (state.me.theme && window.LLMRTheme && state.me.theme !== window.LLMRTheme.get()) window.LLMRTheme.set(state.me.theme);
  $("#version").textContent = "v" + state.me.version;
  applyStaticI18n();
  $("#lang-toggle").textContent = state.lang === "tr" ? "EN" : "TR";
  showApp();
  if (state.me.consent_accepted === false) showConsent();
  if (!state.wired) { setupNav(); state.wired = true; }
  state.uiMode = state.me.ui_mode === "advanced" ? "advanced" : "basic";
  applyMode();
  connectEvents();
  await go(isBasic() ? "basic" : state.section);
}

function showConsent() {
  const btn = h("button", { text: t("consent_accept"), onclick: async () => {
    try {
      await api("/admin/api/settings", "PUT", { consent: true });
      state.me.consent_accepted = true;
      closeModal();
      toast(t("ok"), "ok");
    } catch (e) { toast(e.message, "bad"); }
  }});
  openModal(t("consent_title"), h("div", { class: "stack" },
    h("p", { text: t("consent_body") }),
    h("div", { class: "row end" }, btn)));
}

function setupNav() {
  document.querySelectorAll("#nav button").forEach((b) => {
    b.addEventListener("click", () => go(b.dataset.section));
  });
  document.querySelectorAll("#mode-switch button").forEach((b) => {
    b.addEventListener("click", () => setUIMode(b.dataset.mode));
  });
  $("#logout").addEventListener("click", async () => {
    try { await api("/admin/api/logout", "POST", {}); } catch (_) {}
    state.me = null; state.csrf = ""; showLogin();
  });
  $("#lang-toggle").addEventListener("click", async () => {
    const next = state.lang === "tr" ? "en" : "tr";
    try {
      await api("/admin/api/settings", "PUT", { language: next });
      state.lang = next;
      applyStaticI18n();
      $("#lang-toggle").textContent = next === "tr" ? "EN" : "TR";
      document.querySelectorAll("#nav button").forEach((b) => b.dataset.i18n && (b.textContent = t(b.dataset.i18n)));
      await go(state.section);
    } catch (e) { toast(e.message, "bad"); }
  });
  $("#kill-share").addEventListener("click", async () => {
    if (!confirm(t("confirm_kill"))) return;
    try { await api("/admin/api/sharing/kill", "POST", {}); toast(t("ok"), "ok"); await go("sharing"); }
    catch (e) { toast(e.message, "bad"); }
  });
}

let navSeq = 0;
async function go(section, opts) {
  const silent = !!(opts && opts.silent);
  // Basit kipte tek ekran var: başka bölüme yalnız setUIMode(advanced, hedef) ile geçilir.
  if (isBasic()) section = "basic";
  else if (section === "basic") section = state.advSection || "overview";
  navSeq++;
  state.section = section;
  if (section !== "basic") state.advSection = section;
  document.querySelectorAll("#nav button").forEach((b) => b.classList.toggle("active", b.dataset.section === section));
  const activeBtn = document.querySelector('#nav button.active');
  if (activeBtn && activeBtn.scrollIntoView) activeBtn.scrollIntoView({ inline: "center", block: "nearest" });
  const map = {
    overview: "nav_overview", providers: "nav_providers", routing: "nav_routing",
    requests: "nav_requests", limits: "nav_limits", sharing: "nav_sharing",
    freebies: "nav_freebies", playground: "nav_playground", settings: "nav_settings",
    themes: "nav_themes", basic: "b_title"
  };
  $("#section-title").textContent = t(map[section] || "nav_overview");
  const content = $("#content");
  if (!silent) {
    clear(content);
    content.appendChild(h("p", { class: "muted", text: t("loading") }));
  }
  try {
    if (section === "basic") await renderBasic(silent);
    else if (section === "overview") await renderOverview();
    else if (section === "providers") await renderProviders();
    else if (section === "routing") await renderRouting();
    else if (section === "requests") await renderRequests();
    else if (section === "limits") await renderLimits();
    else if (section === "sharing") await renderSharing();
    else if (section === "freebies") await renderFreebies();
    else if (section === "playground") await renderPlayground();
    else if (section === "settings") await renderSettings();
    else if (section === "themes") renderThemes();
  } catch (e) {
    if (e.message !== "login required") {
      clear(content);
      content.appendChild(h("div", { class: "empty", text: e.message }));
    }
  }
}

// Yeniden çizimde kaydırma konumunu koru: pencere + [data-scroll-key] kapları.
function captureScroll() {
  const state = { windowY: window.scrollY || 0, boxes: {} };
  document.querySelectorAll("[data-scroll-key]").forEach((el) => {
    state.boxes[el.dataset.scrollKey] = el.scrollTop;
  });
  return state;
}

function restoreScroll(state) {
  if (!state) return;
  requestAnimationFrame(() => {
    document.querySelectorAll("[data-scroll-key]").forEach((el) => {
      const top = state.boxes[el.dataset.scrollKey];
      if (typeof top === "number") el.scrollTop = top;
    });
    window.scrollTo(0, state.windowY);
  });
}

// Eski (yavaş kalmış) bir render, kullanıcı başka sayfaya geçtiyse içeriği ezmesin.
function setContentFor(seq, ...nodes) {
  if (seq !== navSeq) return;
  setContent(...nodes);
}

function setContent(...nodes) {
  const content = $("#content");
  const scroll = captureScroll();
  clear(content);
  nodes.flat().forEach((n) => n && content.appendChild(n));
  restoreScroll(scroll);
}

function stat(label, value, sub, spark) {
  return h("div", { class: "card stat" },
    h("div", { class: "label", text: label }),
    h("div", { class: "value", text: value }),
    sub ? h("div", { class: "sub", text: sub }) : null,
    spark || null);
}

function updateChrome(ov) {
  if (!ov) return;
  const today = ov.today || {};
  const pill = $("#usage-pill");
  pill.textContent = t("today") + ": " + num0(today.requests) + " " + t("requests") + " · " + num0(today.tokens) + " " + t("tokens");
  pill.className = "pill";
  const strip = $("#share-strip");
  if (ov.sharing && ov.sharing.mode !== "off") {
    strip.hidden = false;
    const hosts = (ov.sharing.public_hosts || []).join(", ");
    $("#share-strip-text").textContent = ov.sharing.mode + (hosts ? " · " + hosts : "") + (ov.sharing.tls ? " · TLS" : "");
  } else {
    strip.hidden = true;
  }
}


async function renderOverview() {
  const __seq = navSeq;
  const ov = await api("/admin/api/overview");
  state.overview = ov;
  updateChrome(ov);
  const limData = await api("/admin/api/limits").catch(() => ({ providers: [] }));
  const today = ov.today || {};
  const urls = ov.urls || {};
  const copyBtn = (text) => h("button", { class: "ghost small", text: t("copy"), onclick: async () => {
    try { await navigator.clipboard.writeText(text); toast(t("copied"), "ok"); } catch (_) {}
  }});
  const adminURL = urls.admin || state.me.admin_base;
  const clientURL = urls.client_api || (state.me.api_base + "/v1");
  const localURL = urls.local_api || (state.me.api_base + "/v1");
  // Yerel ve ağ adresi farklıysa ikisini de göster: kullanıcı hangisini
  // nereye yazacağını görsün.
  const netURL = urls.public_api || urls.lan_api || "";
  const peopleData = await api("/admin/api/people").catch(() => ({ people: [] }));
  // Duraklatılmış anahtarlar da listelenir (etiket + sürdür düğmesi); silinenler sunucudan zaten gelmez.
  const appKeys = (peopleData.people || []).filter((p) => p.kind === "app")
    .sort((a, b) => (b.id === "master") - (a.id === "master"));
  const hasMaster = appKeys.some((p) => p.id === "master");
  const usedNames = new Set(appKeys.map((p) => p.name));
  let nextNumber = 1;
  while (usedNames.has("API " + nextNumber)) nextNumber += 1;
  const nameInput = h("input", { value: "API " + nextNumber, placeholder: t("api_name_placeholder"), style: "max-width:260px" });
  const apiRows = appKeys.map((p) => h("tr", {},
    h("td", {}, p.id === "master"
      ? h("span", {}, p.name + " ", tag(t("master_tag"), "info"))
      : h("span", {}, p.name, p.disabled ? [" ", tag(t("paused"), "warn")] : null)),
    h("td", {}, keyEye(p.key_prefix, personKeyFetcher(p.id), { stored: p.key_stored })),
    h("td", { text: p.last_used ? when(p.last_used) : "—" }),
    h("td", {}, p.id === "master"
      ? h("button", { class: "ghost small", text: t("reset_key"), onclick: () => resetMaster() })
      : h("div", { class: "row" },
          h("button", { class: "ghost small", text: p.disabled ? t("resume") : t("pause"), onclick: () => pauseKey(p.id, !!p.disabled, "overview") }),
          h("button", { class: "ghost small", style: "color:var(--bad)", text: t("key_delete"), onclick: () => deleteApiKey(p.id) })))));
  const apiTable = appKeys.length
    ? h("div", { class: "table-wrap", style: "margin-top:8px" }, h("table", {},
        h("thead", {}, h("tr", {}, [t("name"), t("key_prefix"), t("last_used"), ""].map((x) => h("th", { text: x })))),
        h("tbody", {}, apiRows)))
    : h("div", { class: "empty", style: "margin-top:8px", text: t("no_api_keys") });
  const connBody = h("div", {},
    h("div", { class: "grid two" },
      field(t("router_admin_url"), h("div", { class: "keyrow" }, h("div", { class: "mono", style: "flex:1", text: adminURL }), copyBtn(adminURL))),
      field(t("local_api_url"), h("div", { class: "keyrow" }, h("div", { class: "mono", style: "flex:1", text: localURL }), copyBtn(localURL)))),
    netURL && netURL !== localURL
      ? h("div", { style: "margin-top:10px" },
          field(urls.public_api ? t("public_api_url") : t("lan_api_url"),
            h("div", { class: "keyrow" }, h("div", { class: "mono", style: "flex:1", text: netURL }), copyBtn(netURL))))
      : null,
    h("p", { class: "hint", style: "margin-top:8px", text: urls.public_api ? t("public_api_note") : urls.lan_api ? t("lan_api_note") : t("local_only_note") }),
    ov.sharing_error ? h("p", { class: "hint bad", style: "margin-top:6px", text: t("sharing_failed") + ": " + ov.sharing_error }) : null,
    h("div", { class: "model-order-note" },
      h("p", { class: "hint", text: t("model_list_order") }),
      h("div", { class: "row", style: "margin-top:4px" },
        h("span", { class: "tag", text: t("model_list_first") }),
        h("span", { class: "mono", text: "code, chat, auto, fast, best" }),
        h("span", { class: "tag", text: t("model_list_then") }),
        h("span", { class: "mono", text: "anthropic/claude-sonnet-5-5" }))));
  const keysBody = h("div", {},
    h("p", { class: "hint", text: t("master_hint") }),
    h("div", { class: "row" },
      h("button", { text: hasMaster ? t("share_with_master") : t("create_master"), onclick: () => quickShare("", false) })),
    h("div", { class: "row", style: "margin-top:10px" },
      nameInput,
      h("button", { class: "ghost", text: t("generate_api"), onclick: () => quickShare(nameInput.value, true) })),
    h("p", { class: "hint", text: (ov.sharing && ov.sharing.mode !== "off") ? t("api_keys_hint") : t("quick_share_hint") }),
    apiTable);
  // Tek satırlık, açılır özetler: bağlantı bilgisi ve API anahtarları.
  const connCard = h("div", { class: "fold-stack" },
    fold(t("connection_info"), [
      h("span", { class: "mono fold-url", text: clientURL }),
      copyBtn(clientURL),
      ov.sharing_error ? h("span", { class: "tag bad", text: t("sharing_failed") }) : null
    ], connBody),
    fold(t("api_keys"), [
      h("span", { class: "tag " + (appKeys.some((p) => !p.disabled) ? "info" : ""), text: String(appKeys.filter((p) => !p.disabled).length) })
    ], keysBody));
  const okRate = today.requests ? (today.ok / today.requests * 100).toFixed(1) + "%" : "—";
  const last14 = (ov.daily_series || []).slice(-14);
  const cards = h("div", { class: "grid four" },
    stat(t("today") + " " + t("requests"), num0(today.requests), t("completed") + ": " + num0(today.ok), sparkline(last14.map((d) => d.requests))),
    stat(t("today") + " " + t("tokens"), num0(today.tokens), "cache read: " + num0(today.cache_read_tokens), sparkline(last14.map((d) => d.tokens))),
    stat(t("success_rate"), okRate, t("error") + ": " + num0(today.errors), sparkline(last14.map((d) => d.errors))),
    stat(t("cache"), pct(ov.cache_ratio), num0(ov.cache_samples) + " " + t("requests")),
    stat(t("month") + " " + t("requests"), num0((ov.month || {}).requests), t("tokens") + ": " + num0((ov.month || {}).tokens)),
    stat(t("people"), num0(ov.people), (ov.sharing || {}).mode || "off"),
    stat(t("avg"), dur(today.avg_duration_ms), t("completed") + ": " + num0(today.ok)),
    stat(t("limit_status"), t("open_limits"), t("limit_note_short"))
  );
  const providerTable = simpleTable([t("provider"), t("requests"), t("tokens"), t("error")],
    (ov.by_provider || []).map((r) => [r.key, num0(r.requests), num0(r.tokens), num0(r.errors)]));
  const modelTable = simpleTable([t("model"), t("requests"), t("tokens"), t("cache")],
    (ov.by_model || []).slice(0, 8).map((r) => [r.key, num0(r.requests), num0(r.tokens), num0(r.cache_read_tokens)]));
  const taskTable = simpleTable([t("task"), t("requests"), t("tokens"), t("error")],
    (ov.by_task || []).map((r) => [r.key, num0(r.requests), num0(r.tokens), num0(r.errors)]));
  const recent = simpleTable([t("time"), t("status"), t("person"), t("model"), t("tokens"), t("duration"), t("reason")],
    (ov.recent || []).slice(0, 12).map((r) => [
      when(r.ts), statusTag(r.status), r.person_name || "owner", r.model,
      num0(r.usage.input_tokens + r.usage.output_tokens + r.usage.cache_write_tokens + r.usage.cache_read_tokens),
      dur(r.duration_ms), h("span", { class: "truncate", text: r.reason, title: r.reason })
    ]), (i) => openRequest((ov.recent || [])[i].id).catch((e) => toast(e.message, "bad")));
  // --- grafikler ---
  const series = ov.daily_series || [];
  const monthly = ov.monthly_series || [];
  const dayLabel = (d) => {
    const dt = new Date(d + "T00:00:00Z");
    return isNaN(dt) ? d : dt.toLocaleDateString(state.lang === "tr" ? "tr-TR" : "en-US", { day: "2-digit", month: "2-digit" });
  };
  const monthLabel = (m) => {
    const dt = new Date(m + "-01T00:00:00Z");
    return isNaN(dt) ? m : dt.toLocaleDateString(state.lang === "tr" ? "tr-TR" : "en-US", { month: "short", year: "2-digit" });
  };
  const charts = h("div", { class: "charts-grid chart-deck", style: "margin-top:14px" },
    seriesCard(t("chart_daily"), t("chart_daily_hint"), series, dayLabel),
    h("div", { class: "card" },
      h("h3", { text: t("chart_monthly") }),
      h("p", { class: "hint", text: t("chart_monthly_hint") }),
      barChart({ data: monthly.map((m) => ({ label: monthLabel(m.day), value: m.requests || 0 })) })),
    h("div", { class: "card" },
      h("h3", { text: t("chart_providers") }),
      h("p", { class: "hint", text: t("chart_providers_hint") }),
      rankList((ov.providers_month || []).map((r) => ({ label: r.key, value: r.requests })), { limit: 10 })),
    h("div", { class: "card" },
      h("h3", { text: t("chart_models") }),
      h("p", { class: "hint", text: t("chart_models_hint") }),
      rankList((ov.models_month || []).map((r) => ({ label: r.key, value: r.requests })), { limit: 10 })));
  const limitRows = (limData.providers || []).filter((r) => r.provider.enabled).slice(0, 8).map((r) => {
    const p = r.provider, u = r.usage || {}, api = (r.api_reported && r.api_reported.payload) || {};
    const remReq = api.requests_remaining !== undefined ? api.requests_remaining : (p.rate_limit_rpd ? Math.max(0, p.rate_limit_rpd - (u.requests_day || 0)) : "—");
    const remTok = api.tokens_remaining !== undefined ? api.tokens_remaining : (p.rate_limit_tpd ? Math.max(0, p.rate_limit_tpd - (u.tokens_day || 0)) : "—");
    return [p.name, num(remReq), num(remTok), num0(u.requests_day), num0(u.tokens_day), api.requests_reset || api.tokens_reset || "—"];
  });
  const quotaHost = h("div", { class: "quota-card", style: "margin-top:14px" }, h("p", { class: "muted", text: t("loading") }));
  setContentFor(__seq, 
    connCard,
    cards,
    charts,
    quotaHost,
    h("div", { class: "grid three", style: "margin-top:14px" },
      h("div", { class: "card" }, h("h3", { text: t("provider") }), providerTable),
      h("div", { class: "card" }, h("h3", { text: t("model") }), modelTable),
      h("div", { class: "card" }, h("h3", { text: t("task") }), taskTable)),
    h("div", { class: "grid two", style: "margin-top:14px" },
      healthCard({ health: ov.health }, num0, 10),
      h("div", { class: "card" }, h("h3", { text: t("remaining_limits") }),
        h("p", { class: "hint", text: t("claude_note") }),
        simpleTable([t("provider"), t("remaining_requests"), t("remaining_tokens"), t("requests_day"), t("tokens_day"), t("reset")], limitRows),
        h("button", { style: "margin-top:8px", text: t("open_limits"), onclick: () => go("limits") }))),
    h("div", { class: "card", style: "margin-top:14px" },
      h("div", { class: "row between" }, h("h3", { text: t("nav_requests") }), h("button", { class: "ghost small", text: t("refresh"), onclick: () => go("overview") })),
      recent)
  );
  renderQuotaCard(quotaHost).catch((e) => quotaHost.replaceChildren(h("div", { class: "empty", text: e.message })));
}

// --- kotalar: Claude (abonelik, otomatik), Command Code, Alibaba Cloud, üçüncü taraf (elle) ---

function resetIn(iso) {
  const ts = Date.parse(iso || "");
  if (!ts) return "";
  const m = Math.round((ts - Date.now()) / 60000);
  if (m <= 0) return t("quota_reset_now");
  const d = Math.floor(m / 1440), hh = Math.floor((m % 1440) / 60), mm = m % 60;
  const txt = d ? d + " " + t("quota_d") + " " + hh + " " + t("quota_h") : hh ? hh + " " + t("quota_h") + " " + mm + " " + t("quota_m") : mm + " " + t("quota_m");
  return t("quota_resets_in") + " " + txt;
}

// Kota ölçeri: ad, doluluk çubuğu, değer ve sıfırlanma. frac 0..1 veya null.
function meter(label, frac, valueText, sub, actions) {
  const f = (frac == null || !isFinite(frac)) ? null : Math.max(0, Math.min(1, frac));
  const level = f == null ? "" : f >= 0.9 ? "bad" : f >= 0.7 ? "warn" : "ok";
  return h("div", { class: "qmeter" },
    h("div", { class: "qm-head" },
      h("span", { class: "qm-name", text: label }),
      h("span", { class: "qm-val" + (level ? " " + level : ""), text: valueText }),
      actions || null),
    f == null ? null : h("div", { class: "qm-track", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": String(Math.round(f * 100)), "aria-label": label },
      h("div", { class: "qm-fill " + level, style: "width:" + (f * 100).toFixed(1) + "%" })),
    sub ? h("div", { class: "qm-sub", text: sub }) : null);
}

const QUOTA_PRESETS = {
  commandcode: {
    Go: [["5 saat", 2], ["Haftalık", 5], ["Aylık", 10]],
    Pro: [["5 saat", 22], ["Haftalık", 55], ["Aylık", 110]],
    "Max 20×": [["5 saat", 90], ["Haftalık", 180], ["Aylık", 300]]
  }
};

async function saveQuotas(list) {
  await api("/admin/api/quotas", "PUT", { quotas: list });
}

function quotaForm(group, existing, list, reload) {
  const q = existing || { name: "", group, unit: group === "other" ? "" : "USD", limit: 0, used: 0, reset_at: "", note: "" };
  const name = h("input", { value: q.name, placeholder: t("quota_name_ph") });
  const unit = h("input", { value: q.unit, placeholder: "USD / token / istek" });
  const limit = h("input", { type: "number", min: "0", step: "any", value: String(q.limit) });
  const used = h("input", { type: "number", min: "0", step: "any", value: String(q.used) });
  const reset = h("input", { type: "datetime-local", value: localDT(q.reset_at) });
  const note = h("input", { value: q.note || "", placeholder: t("quota_note_ph") });
  const err = h("p", { class: "error", role: "alert" });
  const body = h("div", { class: "stack" },
    field(t("quota_name"), name),
    h("div", { class: "grid two" }, field(t("quota_limit"), limit), field(t("quota_used"), used)),
    h("div", { class: "grid two" }, field(t("quota_unit"), unit), field(t("quota_reset"), reset)),
    field(t("quota_note"), note), err,
    h("div", { class: "row end" },
      h("button", { class: "ghost", type: "button", text: t("close"), onclick: closeModal }),
      h("button", { type: "button", text: t("save"), onclick: async () => {
        const next = { id: q.id || "", name: name.value.trim(), group: q.group, unit: unit.value.trim(),
          limit: Number(limit.value) || 0, used: Number(used.value) || 0,
          reset_at: reset.value ? new Date(reset.value).toISOString() : "", note: note.value.trim() };
        if (!next.name) { err.textContent = t("quota_name_required"); return; }
        const out = existing ? list.map((x) => (x.id === q.id ? next : x)) : list.concat([next]);
        try { await saveQuotas(out); closeModal(); toast(t("ok"), "ok"); await reload(); }
        catch (e) { err.textContent = e.message; }
      } })));
  openModal(existing ? t("quota_edit") : t("quota_add"), body);
}

function manualMeters(group, data, reload, readOnly) {
  const list = data.manual || [];
  const mine = list.filter((x) => x.group === group);
  const nodes = mine.map((q) => {
    const frac = q.limit > 0 ? q.used / q.limit : null;
    const unit = q.unit ? " " + q.unit : "";
    const val = q.limit > 0 ? num(+q.used.toFixed(2)) + " / " + num(+q.limit.toFixed(2)) + unit : num(+q.used.toFixed(2)) + unit;
    const acts = readOnly ? null : h("span", { class: "qm-acts" },
      h("button", { class: "ghost small", type: "button", text: t("edit"), onclick: () => quotaForm(group, q, list, reload) }),
      h("button", { class: "ghost small", type: "button", style: "color:var(--bad)", text: t("delete"), onclick: async () => {
        if (!confirm(t("confirm_delete_quota"))) return;
        try { await saveQuotas(list.filter((x) => x.id !== q.id)); await reload(); } catch (e) { toast(e.message, "bad"); }
      } }));
    return meter(q.name, frac, val, [q.reset_at ? resetIn(q.reset_at) : "", q.note || ""].filter(Boolean).join(" · "), acts);
  });
  return nodes;
}

function measuredLine(data, test) {
  const rows = (data.usage || []).filter(test);
  if (!rows.length) return null;
  const sum = (k) => rows.reduce((a, r) => a + (r[k] || 0), 0);
  return h("p", { class: "hint qm-measured", text: t("quota_measured") + ": " + num0(sum("requests_day")) + " " + t("requests") + " · " + num0(sum("tokens_day")) + " " + t("tokens") + " (" + t("today") + ") · " + num0(sum("tokens_month")) + " " + t("tokens") + " (" + t("month") + ")" });
}

function quotaPanel(title, tag, children) {
  return h("div", { class: "card qpanel" },
    h("div", { class: "row between" }, h("h3", { text: title }), tag || null),
    h("div", { class: "stack" }, children));
}

// Dış kaynaktan gelen değer: epoch (sn/ms) zaman damgaları yerel tarihe çevrilir; Basit kipte
// true/false "Evet/Hayır" olur. Başka değer olduğu gibi kalır.
function fmtExtValue(key, value, basic) {
  const v = String(value === undefined || value === null ? "" : value);
  const last = String(key || "").split(".").pop();
  if (/(At|Date|Time|Until)$/.test(last) && /^\d{10,13}$/.test(v)) {
    const d = new Date(v.length <= 11 ? Number(v) * 1000 : Number(v));
    if (!isNaN(d) && d.getFullYear() > 2000) return d.toLocaleString(state.lang === "tr" ? "tr-TR" : "en-US");
  }
  if (basic && (v === "true" || v === "false")) return t(v === "true" ? "b_yes" : "b_no");
  return v;
}

// Dış kaynaktan gelen düzleştirilmiş satırlar (şema belgesiz olduğundan olduğu gibi gösterilir).
function extRows(fields, basic) {
  const rows = (fields || []).map((f) => h("div", { class: "qx-row" },
    h("span", { class: "qx-key mono", text: f.key, title: f.key }), h("span", { class: "qx-val", text: fmtExtValue(f.key, f.value, basic) })));
  return h("div", { class: "qx" + (basic ? " b-qx" : "") }, rows);
}

// Basit kip: dış kaynak değerlerinden en çok 5 yararlı satır (etiketli), kalanı kapalı "Ayrıntı" açılırında.
// picks: [{label, keys:[...], unit?}] — bilinen alanlar; hiçbiri yoksa ilk 4 alan olduğu gibi gösterilir.
function extBasic(fields, picks) {
  fields = fields || [];
  const by = {};
  fields.forEach((f) => { by[f.key] = f.value; });
  const used = new Set();
  const lines = [];
  (picks || []).forEach((pk) => {
    const have = pk.keys.filter((k) => by[k] !== undefined);
    if (!have.length) return;
    have.forEach((k) => used.add(k));
    const val = have.map((k) => {
      const raw = by[k];
      return /^-?\d+(\.\d+)?$/.test(raw) && !/^\d{10,13}$/.test(raw) ? num(+Number(raw).toFixed(2)) : fmtExtValue(k, raw, true);
    }).join(" / ");
    lines.push([t(pk.label), val + (pk.unit ? " " + t(pk.unit) : "")]);
  });
  if (!lines.length) {
    fields.slice(0, 4).forEach((f) => { used.add(f.key); lines.push([f.key, fmtExtValue(f.key, f.value, true)]); });
  }
  const rest = fields.filter((f) => !used.has(f.key));
  const rows = h("div", { class: "qx b-qx" }, lines.map(([k, v]) => h("div", { class: "qx-row" },
    h("span", { class: "qx-lbl", text: k, title: k }), h("span", { class: "qx-val", text: v }))));
  return [rows, rest.length ? h("details", { class: "b-detail" },
    h("summary", { text: t("b_detail") + " (" + rest.length + ")" }), extRows(rest, true)) : null];
}
const CC_PICKS = [
  { label: "b_q_cc_monthly", keys: ["credits.monthlyCredits"] },
  { label: "b_q_cc_purchased", keys: ["credits.purchasedCredits"] },
  { label: "b_q_cc_free", keys: ["credits.freeCredits"] },
  { label: "b_q_cc_sandbox", keys: ["sandboxMinutes.usedMinutes", "sandboxMinutes.limitMinutes"], unit: "quota_m" },
  { label: "b_q_cc_reset", keys: ["sandboxMinutes.resetAt"] }
];

function cmdBlock(cmd) {
  return h("div", { class: "keyrow" }, h("pre", { class: "mono codeblock", style: "flex:1;margin:0", text: cmd }),
    h("button", { class: "ghost small", type: "button", text: t("copy"), onclick: async () => {
      try { await navigator.clipboard.writeText(cmd); toast(t("copied"), "ok"); } catch (_) {}
    } }));
}

function bailianBlock(b, basic) {
  if (b.ok) return basic ? extBasic(b.fields, null) : [extRows(b.fields), h("p", { class: "hint", text: t("quota_ali_cli_note") })];
  if (b.state === "login") return [h("p", { class: "hint", text: t(basic ? "b_q_ali_login" : "quota_ali_login") }), cmdBlock(b.hint || "bl auth login --console")];
  if (b.state === "missing") return basic
    ? [h("div", { class: "empty", text: t("quota_ali_missing") }), cmdBlock(b.hint || "bl auth login --console")]
    : [h("div", { class: "empty", text: t("quota_ali_missing") }), h("p", { class: "hint", text: t("quota_ali_howto") }), cmdBlock(b.hint || "bl auth login --console")];
  return [h("p", { class: "hint bad", text: b.error || t("no_data") })];
}

// --- otomatik kota durumu: etkin sağlayıcı başına tek satır ---

// Kota penceresinin ölçeri: yüzde ya da kalan/limit; limit yoksa yalnız değer (çubuk çizilmez).
function quotaWindowMeter(w) {
  const labels = { five_hour: t("quota_5h"), week: t("quota_7d"), week_opus: t("quota_7d") + " · Opus", week_sonnet: t("quota_7d") + " · Sonnet",
    day: t("qa_day"), month: t("qa_month"), balance: t("qa_balance"), free_day: t("qa_free_day") };
  const unit = { usd: "USD", cny: "CNY", requests: t("requests"), tokens: t("tokens"), credits: t("qa_credits") }[w.unit] || "";
  const fmt = (v) => num(+Number(v).toFixed(2));
  const has = (v) => v !== undefined && v !== null;
  let frac = null, val = "—";
  if (w.key === "balance" && has(w.remaining)) {
    // Bakiyede asıl bilgi kalan tutardır (eksiye de düşebilir), yalnız "%100 kullanıldı" değil.
    if (has(w.used_percent)) frac = w.used_percent / 100;
    else if (w.limit > 0) frac = 1 - w.remaining / w.limit;
    val = t("qa_left") + " " + fmt(w.remaining) + (w.limit > 0 ? " / " + fmt(w.limit) : "") + " " + unit;
  } else if (has(w.used_percent)) {
    frac = w.used_percent / 100;
    const n = Math.floor(w.used_percent); // aşağı yuvarla: %99,9 "bitti" görünmesin
    val = t("quota_used") + " " + (state.lang === "tr" ? "%" + n : n + "%");
  } else if (has(w.remaining)) {
    if (w.limit > 0) frac = 1 - w.remaining / w.limit;
    val = t("qa_left") + " " + fmt(w.remaining) + (w.limit > 0 ? " / " + fmt(w.limit) : "") + " " + unit;
  } else if (has(w.used)) {
    if (w.limit > 0) frac = w.used / w.limit;
    val = t("quota_used") + " " + fmt(w.used) + (w.limit > 0 ? " / " + fmt(w.limit) : "") + " " + unit;
  }
  return meter(labels[w.key] || w.key, frac, val.trim(), w.resets_at ? resetIn(w.resets_at) : "");
}

function quotaAutoRow(p, intervalMin) {
  const windows = p.windows || [];
  // Sunucudaki bayatlık sınırı: aralığın 3 katı, en az 30 dk.
  const age = Date.now() - Date.parse(p.fetched_at || 0);
  const stale = age < -300000 || age > Math.max(3 * intervalMin, 30) * 60000; // -5 dk: tarayıcı saati payı
  const badge = p.status === "pending" ? tag(t("qa_pending"))
    : p.source === "measured" ? tag(t("qa_measured"), "info")
    : p.status === "ok" && windows.length && !stale ? tag(t("qa_exact"), "ok") : tag(t("qa_unknown"));
  const states = p.states || {};
  const marks = [];
  // states yalnız sağlayıcıda bulunan sınıfları taşır.
  const paid = states.subscription === "empty" && states.credit === "empty";
  if (paid) marks.push(tag(t("qa_empty") + ": " + t("qa_end_paid"), "bad"));
  ["free", "subscription", "credit"].forEach((c) => {
    if (states[c] === "empty") { if (!paid || c === "free") marks.push(tag(t("qa_empty") + ": " + t("qa_end_" + c), "bad")); }
    else if (states[c] === "low") marks.push(tag(t("qa_low") + ": " + t("qa_low_" + c), "warn"));
  });
  if (!marks.length && Object.values(states).includes("ok")) marks.push(tag(t("qa_ok"), "ok"));
  const problem = p.status === "login" || p.status === "error";
  return h("div", { class: "qp-row" },
    h("div", { class: "qp-head" },
      h("span", { class: "qp-name", text: p.name || p.id }), badge, marks,
      p.free_models === null || p.free_models === undefined ? null : h("span", { class: "hint", text: num(p.free_models) + " " + t("qa_free_models") }),
      p.fetched_at ? h("span", { class: "hint qp-when", text: t("qa_last_check") + ": " + when(p.fetched_at) }) : null),
    windows.length ? h("div", { class: "qp-meters" }, windows.map(quotaWindowMeter)) : null,
    p.note ? h("p", { class: "hint" + (problem ? " bad" : ""), text: p.note }) : null,
    p.source === "measured" ? h("p", { class: "hint qm-measured", text: t("quota_measured") + ": " + num0(p.requests_day) + " " + t("requests") + " · " + num0(p.tokens_day) + " " + t("tokens") + " (" + t("today") + ")" }) : null);
}

function quotaAutoPanel(data, reload) {
  const interval = data.auto ? data.auto.interval_minutes : 0;
  const mins = [0, 5, 10, 30, 60];
  if (!mins.includes(interval)) mins.push(interval); // komut satırından verilmiş başka bir değer
  const select = selectEl("quota-interval", mins.map((m) => [String(m), m ? m + " " + t("quota_m") : t("qa_off")]), String(interval));
  select.addEventListener("change", async () => {
    select.blur(); // odak kalırsa kendiliğinden yenileme durur
    try {
      await api("/admin/api/quotas/settings", "PUT", { interval_minutes: Number(select.value) });
      toast(t("ok"), "ok");
    } catch (e) { toast(e.message, "bad"); }
    reload().catch((e) => toast(e.message, "bad"));
  });
  const rows = (data.providers || []).map((p) => quotaAutoRow(p, interval));
  return h("div", { class: "card qp-card" },
    h("div", { class: "row between" }, h("h3", { text: t("qa_title") }),
      h("label", { class: "row qp-interval" }, h("span", { class: "hint", text: t("qa_interval") }), select)),
    rows.length ? rows : h("div", { class: "empty", text: t("qa_none") }));
}

// opts.basic: Basit kip. Elle kota düzenleme/ekleme/silme denetimleri gizlenir; boş paneller çizilmez.
async function renderQuotaCard(host, opts) {
  const basic = !!(opts && opts.basic);
  let data;
  const load = async (refresh) => {
    data = await api("/admin/api/quotas" + (refresh ? "?refresh=1" : ""));
    draw();
  };
  const reload = () => load(false);
  const addBtn = (group, list) => basic ? null : h("button", { class: "ghost small", type: "button", text: "+ " + t("quota_add"), onclick: () => quotaForm(group, null, list, reload) });
  const addRow = (btn) => btn ? h("div", { class: "row" }, btn) : null;
  const presetBtns = (group, list) => {
    const pre = QUOTA_PRESETS[group];
    if (basic) return null;
    if (!pre || list.some((x) => x.group === group)) return null;
    return h("div", { class: "row" }, h("span", { class: "hint", text: t("quota_preset") }),
      ...Object.keys(pre).map((plan) => h("button", { class: "ghost small", type: "button", text: plan, onclick: async () => {
        const add = pre[plan].map(([name, limit]) => ({ id: "", name: name, group, unit: "USD", limit, used: 0, reset_at: "", note: "" }));
        try { await saveQuotas(list.concat(add)); await reload(); } catch (e) { toast(e.message, "bad"); }
      } })));
  };
  function draw() {
    const list = data.manual || [];
    const c = data.claude || {};
    const claudeLabels = { five_hour: t("quota_5h"), seven_day: t("quota_7d"), seven_day_opus: t("quota_7d") + " · Opus", seven_day_sonnet: t("quota_7d") + " · Sonnet" };
    const claudeBody = c.ok
      ? (c.windows || []).map((w) => meter(claudeLabels[w.key] || w.key, w.utilization / 100, "%" + Math.round(w.utilization), resetIn(w.resets_at)))
      : [h("div", { class: "empty", text: c.error || t("no_data") })];
    const claudeTag = c.plan ? h("span", { class: "tag info", text: c.plan }) : null;
    const cc = manualMeters("commandcode", data, reload, basic);
    const ali = manualMeters("alibaba", data, reload, basic);
    const oth = manualMeters("other", data, reload, basic);
    const isCC = (r) => /command\s*code|commandcode/i.test(r.name + " " + r.id) && r.kind !== "claudecode";
    const isAli = (r) => r.id === "dashscope" || r.kind === "dashscope";
    const ccLive = !!(data.commandcode && data.commandcode.ok);
    const grid = h("div", { class: basic ? "b-qgrid" : "grid two qgrid" },
      quotaPanel(t("quota_claude"), claudeTag, [...claudeBody, h("p", { class: "hint", text: t(basic ? "b_q_claude_note" : "quota_claude_note") })]),
      // Basit kipte veri olmayan paneller (Command Code, "diğer") çizilmez; boş "kota girilmedi" kutusu da çizilmez.
      basic && !ccLive && !cc.length ? null : quotaPanel("Command Code", null, [
        ...(ccLive ? (basic ? extBasic(data.commandcode.fields, CC_PICKS) : [h("div", { class: "hint", text: t("quota_cc_live") }), extRows(data.commandcode.fields)])
          : data.commandcode && data.commandcode.state === "error" ? [h("p", { class: "hint bad", text: data.commandcode.error })] : []),
        ...(cc.length ? cc : basic ? [] : [h("div", { class: "empty", text: t("quota_manual_empty") })]),
        presetBtns("commandcode", list), measuredLine(data, isCC), addRow(addBtn("commandcode", list)),
        basic && ccLive ? null : h("p", { class: "hint", text: t(basic ? "b_q_cc_note" : "quota_cc_note") })]),
      quotaPanel("Alibaba Cloud", null, [
        ...bailianBlock(data.bailian || {}, basic),
        ...ali,
        measuredLine(data, isAli), addRow(addBtn("alibaba", list)),
        h("p", { class: "hint", text: t(basic ? "b_q_ali_note" : "quota_ali_note") })]),
      basic && !oth.length ? null : quotaPanel(t("quota_other"), null, [
        ...(oth.length ? oth : [h("div", { class: "empty", text: t("quota_other_empty") })]),
        addRow(addBtn("other", list))]));
    host.replaceChildren(
      h("div", { class: "row between" },
        h("h3", { text: t("quota_title") }),
        h("button", { class: "ghost small", type: "button", text: t("refresh"), onclick: () => load(true).catch((e) => toast(e.message, "bad")) })),
      quotaAutoPanel(data, reload),
      grid);
  }
  await load(false);
}


// Göz işareti: anahtarın tamamını gösterir/gizler. fetchKey() {api_key} döndürür.
// opts (isteğe bağlı): {stored:false} tam anahtar saklı değil (yalnız ön ek + açıklama),
// {initial:"anahtar"} açık başlatır, {onChange(anahtar|null)} açma/kapama bildirimi (yeniden
// çizimde durumu korumak için), {noCopy:true} kopyala düğmesini gizler.
function keyEye(prefix, fetchKey, opts) {
  opts = opts || {};
  const txt = h("span", { class: "mono keytext", text: prefix + "…" });
  let shown = false;
  const btn = h("button", { class: "ghost small eye", type: "button", title: t("show_key"), "aria-label": t("show_key"), text: "👁" });
  const paint = (key) => {
    shown = !!key;
    txt.textContent = key ? key : prefix + "…";
    btn.textContent = key ? "🙈" : "👁";
    btn.title = btn["aria-label"] = key ? t("hide_key") : t("show_key");
    btn.setAttribute("aria-label", btn.title);
    btn.setAttribute("aria-pressed", key ? "true" : "false");
  };
  const failToast = (e) => toast(/key_not_stored/.test(e.message || "") ? t("key_not_stored") : e.message, "bad");
  btn.onclick = async () => {
    if (opts.stored === false) { toast(t("key_not_stored"), "warn"); return; }
    if (shown) { paint(null); if (opts.onChange) opts.onChange(null); return; }
    try {
      const r = await fetchKey();
      paint(r.api_key);
      if (opts.onChange) opts.onChange(r.api_key);
    } catch (e) { failToast(e); }
  };
  if (opts.initial) paint(opts.initial);
  const copy = h("button", { class: "ghost small", type: "button", text: t("copy"), onclick: async () => {
    try { const r = await fetchKey(); await navigator.clipboard.writeText(r.api_key); toast(t("copied"), "ok"); }
    catch (e) { failToast(e); }
  }});
  return h("div", { class: "keyrow", style: "gap:6px;flex-wrap:wrap" }, txt, btn, opts.noCopy || opts.stored === false ? null : copy);
}
const personKeyFetcher = (id) => () => api("/admin/api/people/" + encodeURIComponent(id) + "/reveal-key", "POST", {});

async function deleteApiKey(id) {
  if (!confirm(t("confirm_delete_api"))) return;
  try {
    await api("/admin/api/people/" + encodeURIComponent(id), "DELETE");
    toast(t("ok"), "ok");
    await reloadView("overview");
  } catch (e) { toast(e.message, "bad"); }
}

// Anahtarı duraklatır/sürdürür (geri alınabilir). Silmeden farklı olarak anahtar kalır.
async function pauseKey(id, enabled, section) {
  try {
    const r = await api("/admin/api/people/" + encodeURIComponent(id) + "/enabled", "POST", { enabled });
    if (r && r.warning) toast(r.warning, "bad"); else toast(t("ok"), "ok");
    await reloadView(section || "overview");
  } catch (e) { toast(e.message, "bad"); await reloadView(section || "overview").catch(() => {}); }
}

// Bir değişiklikten sonra görünümü tazeler: Basit kipte yerinde (açık anahtarlar bozulmaz), Gelişmişte bölümü yeniden çizer.
async function reloadView(section) {
  if (isBasic()) return refreshBasic();
  return go(section);
}

async function resetMaster() {
  if (!confirm(t("master_reset_confirm"))) return;
  try {
    const r = await api("/admin/api/master-key/reset", "POST", {});
    openModal(t("master_key"), keyReveal(r.api_key));
    await reloadView("overview");
  } catch (e) { toast(e.message, "bad"); }
}

async function quickShare(name, makeNew) {
  try {
    const clean = (name || "").trim();
    const r = await api("/admin/api/quick-share", "POST", makeNew ? { new: true, name: clean } : {});
    const copyRow = (text) => h("div", { class: "keyrow" },
      h("div", { class: "mono", style: "flex:1;word-break:break-all", text }),
      h("button", { class: "ghost small", text: t("copy"), onclick: async () => {
        try { await navigator.clipboard.writeText(text); toast(t("copied"), "ok"); } catch (_) {}
      }}));
    openModal(t("quick_share_title"), h("div", { class: "stack" },
      h("p", { class: "hint", text: r.master ? t("master_note") : t("quick_share_note") }),
      h("div", { class: "field" }, h("label", { text: "API URL" }), copyRow(r.base_url)),
      h("div", { class: "field" }, h("label", { text: t("api_key") }), copyRow(r.api_key)),
      h("pre", {
        class: "mono codeblock",
        text: `curl ${r.base_url}/chat/completions \\\n  -H "Authorization: Bearer ${r.api_key}" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model":"auto","messages":[{"role":"user","content":"Merhaba"}]}'`
      })));
    await reloadView("overview");
  } catch (e) { toast(e.message, "bad"); }
}

function statusTag(s) {
  const map = { ok: "ok", error: "bad", refused: "warn", budget: "warn", cancelled: "", rate_limited: "warn" };
  return tag(s || "?", map[s] || "");
}

// --- grafikler (bağımlılık yok, saf SVG) --------------------------------

const SVGNS = "http://www.w3.org/2000/svg";
function svgEl(name, attrs) {
  const el = document.createElementNS(SVGNS, name);
  for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, String(v));
  return el;
}

// Basit sütun grafiği. data: [{label, value, sub}]
function barChart({ data, height = 150, fmt = num0, color = "var(--accent)" }) {
  const max = Math.max(1, ...data.map((d) => Number(d.value) || 0));
  const gap = 3;
  const n = Math.max(1, data.length);
  const w = 100 / n;
  const svg = svgEl("svg", {
    viewBox: `0 0 100 ${height}`,
    preserveAspectRatio: "none",
    class: "chart-svg",
    height,
  });
  data.forEach((d, i) => {
    const v = Number(d.value) || 0;
    const h = v <= 0 ? 0.6 : Math.max(1.5, (v / max) * (height - 12));
    const bar = svgEl("rect", {
      x: (i * w + gap / 2).toFixed(2),
      y: (height - 10 - h).toFixed(2),
      width: Math.max(0.6, w - gap).toFixed(2),
      height: h.toFixed(2),
      rx: 0.8,
      fill: color,
    });
    const title = svgEl("title", {});
    title.textContent = `${d.label}: ${fmt(v)}${d.sub ? " · " + d.sub : ""}`;
    bar.appendChild(title);
    svg.appendChild(bar);
  });
  const wrap = h("div", { class: "chart" }, svg,
    h("div", { class: "chart-axis" },
      h("span", { text: data[0] ? data[0].label : "" }),
      h("span", { text: data.length ? data[data.length - 1].label : "" })));
  const peak = data.reduce((a, d) => (Number(d.value) || 0) > (Number(a.value) || 0) ? d : a, { value: 0, label: "" });
  return h("div", {},
    wrap,
    h("p", { class: "hint", style: "margin-top:6px", text: t("chart_peak") + ": " + fmt(peak.value || 0) + (peak.label ? " (" + peak.label + ")" : "") }));
}

// --- kompakt satır (açılır) ve gelişmiş grafikler --------------------------

// Tek satırlık özet + açılır gövde. Özetteki düğmeler satırı açıp kapatmaz.
function fold(title, summaryNodes, body) {
  const sum = h("summary", { class: "fold-sum" },
    h("span", { class: "fold-title", text: title }),
    h("span", { class: "fold-meta" }, summaryNodes));
  sum.addEventListener("click", (e) => { if (e.target.closest("button")) e.preventDefault(); });
  return h("details", { class: "fold" }, sum, h("div", { class: "fold-body" }, body));
}

function niceMax(v) {
  if (v <= 0) return 1;
  const p = Math.pow(10, Math.floor(Math.log10(v)));
  const f = v / p;
  return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * p;
}

// Küçük çizgi grafik (gösterge kutuları için). values: sayı dizisi.
function sparkline(values) {
  const v = (values || []).map((x) => Number(x) || 0);
  if (v.length < 2 || Math.max(...v) <= 0) return null;
  const max = Math.max(...v);
  const pts = v.map((x, i) => (i / (v.length - 1) * 100).toFixed(1) + "," + (26 - (x / max) * 22).toFixed(1));
  const svg = svgEl("svg", { viewBox: "0 0 100 28", preserveAspectRatio: "none", class: "spark", "aria-hidden": "true" });
  svg.appendChild(svgEl("polyline", { points: pts.join(" "), class: "spark-line", "vector-effect": "non-scaling-stroke" }));
  return svg;
}

// Alan grafiği: ızgara, y ekseni, imleçle değer okuma (klavye: ok tuşları).
// data: [{label, value, mark}]; mark=true olan noktalar işaretlenir (ör. hatalı gün).
function areaChart({ data, height = 190, fmt = num0, unit = "" }) {
  const n = data.length;
  if (!n) return h("div", { class: "empty", text: t("no_data") });
  const vals = data.map((d) => Number(d.value) || 0);
  const max = niceMax(Math.max(...vals));
  const W = 600, H = 100;
  const x = (i) => (n === 1 ? 50 : (i / (n - 1)) * W);
  const y = (v) => H - (v / max) * H;
  const svg = svgEl("svg", { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: "none", class: "area-svg", height });
  const defs = svgEl("defs", {});
  const grad = svgEl("linearGradient", { id: "ag" + Math.random().toString(36).slice(2, 7), x1: 0, y1: 0, x2: 0, y2: 1 });
  grad.appendChild(svgEl("stop", { offset: "0%", class: "ag-top" }));
  grad.appendChild(svgEl("stop", { offset: "100%", class: "ag-bot" }));
  defs.appendChild(grad); svg.appendChild(defs);
  [0, 0.25, 0.5, 0.75, 1].forEach((f) => svg.appendChild(svgEl("line", { x1: 0, x2: W, y1: H - f * H, y2: H - f * H, class: "area-grid", "vector-effect": "non-scaling-stroke" })));
  const line = vals.map((v, i) => (i ? "L" : "M") + x(i).toFixed(1) + " " + y(v).toFixed(1)).join(" ");
  svg.appendChild(svgEl("path", { d: line + ` L${x(n - 1)} ${H} L${x(0)} ${H} Z`, fill: `url(#${grad.id})`, class: "area-fill" }));
  svg.appendChild(svgEl("path", { d: line, class: "area-line", "vector-effect": "non-scaling-stroke" }));

  const wrap = h("div", { class: "area-wrap", tabindex: "0", role: "img", "aria-label": t("chart_daily") });
  const plot = h("div", { class: "area-plot", style: "height:" + height + "px" }, svg);
  [0, 0.5, 1].forEach((f) => plot.appendChild(h("span", { class: "area-tick", style: "bottom:" + (f * 100) + "%", text: num0(max * f) })));
  const dot = h("span", { class: "area-dot", hidden: true });
  const cross = h("span", { class: "area-cross", hidden: true });
  const tip = h("div", { class: "area-tip", hidden: true });
  plot.append(cross, dot, tip);
  data.forEach((d, i) => { if (d.mark) plot.appendChild(h("span", { class: "area-mark", title: d.label,
    style: `left:${(n === 1 ? 50 : i / (n - 1) * 100)}%;bottom:calc(${(vals[i] / max) * 100}% - 3px)` })); });
  // son nokta her zaman görünür
  plot.appendChild(h("span", { class: "area-end", style: `left:${n === 1 ? 50 : 100}%;bottom:calc(${(vals[n - 1] / max) * 100}% - 4px)` }));
  const show = (i) => {
    i = Math.max(0, Math.min(n - 1, i));
    const left = n === 1 ? 50 : (i / (n - 1)) * 100;
    cross.hidden = dot.hidden = tip.hidden = false;
    cross.style.left = dot.style.left = left + "%";
    dot.style.bottom = `calc(${(vals[i] / max) * 100}% - 5px)`;
    tip.replaceChildren(h("strong", { text: fmt(vals[i]) + (unit ? " " + unit : "") }), h("span", { text: data[i].label }));
    tip.style.left = left + "%";
    tip.classList.toggle("flip", left > 70);
    wrap.dataset.idx = String(i);
  };
  const hide = () => { cross.hidden = dot.hidden = tip.hidden = true; };
  plot.addEventListener("pointermove", (e) => {
    const r = plot.getBoundingClientRect();
    show(Math.round(((e.clientX - r.left) / r.width) * (n - 1)));
  });
  plot.addEventListener("pointerleave", hide);
  wrap.addEventListener("keydown", (e) => {
    const cur = Number(wrap.dataset.idx || n - 1);
    if (e.key === "ArrowLeft") { show(cur - 1); e.preventDefault(); }
    else if (e.key === "ArrowRight") { show(cur + 1); e.preventDefault(); }
    else if (e.key === "Escape") hide();
  });
  wrap.addEventListener("blur", hide);
  const axis = h("div", { class: "area-axis" },
    h("span", { text: data[0].label }), h("span", { text: data[Math.floor((n - 1) / 2)].label }), h("span", { text: data[n - 1].label }));
  const total = vals.reduce((a, b) => a + b, 0);
  const peakI = vals.indexOf(Math.max(...vals));
  const meta = h("div", { class: "area-meta" },
    h("span", {}, t("chart_total"), " ", h("b", { text: fmt(total) })),
    h("span", {}, t("chart_peak"), " ", h("b", { text: fmt(vals[peakI]) }), " ", h("i", { text: data[peakI].label })),
    h("span", {}, t("chart_avg"), " ", h("b", { text: fmt(total / n) })));
  wrap.append(plot, axis, meta);
  return wrap;
}

// Sekmeli grafik kartı: istek / token / hata arasında geçiş (aynı eksen, tek seri).
// opts (isteğe bağlı): {kind: açılışta seçili sekme, onKind(k): sekme değişince çağrılır} — Basit ekran
// kartı yeniden kurulduğunda seçili sekmenin korunması için.
function seriesCard(title, hint, series, label, opts) {
  const kinds = [["requests", t("requests"), num0], ["tokens", t("tokens"), num0], ["errors", t("error"), num0]];
  let cur = opts && kinds.some((k) => k[0] === opts.kind) ? opts.kind : "requests";
  const holder = h("div", {});
  const tabs = h("div", { class: "seg", role: "tablist" });
  const draw = () => {
    holder.replaceChildren(areaChart({
      data: series.map((d) => ({ label: label(d.day), value: d[cur] || 0, mark: cur !== "errors" && (d.errors || 0) > 0 })),
      unit: ""
    }));
    [...tabs.children].forEach((b) => b.setAttribute("aria-selected", b.dataset.k === cur ? "true" : "false"));
  };
  kinds.forEach(([k, name]) => tabs.appendChild(h("button", { type: "button", class: "seg-btn ghost small", role: "tab", "data-k": k, text: name,
    onclick: () => { cur = k; draw(); if (opts && opts.onKind) opts.onKind(k); } })));
  draw();
  return h("div", { class: "card chart-card" },
    h("div", { class: "row between" }, h("h3", { text: title }), tabs),
    h("p", { class: "hint", text: hint }), holder);
}

// Yatay çubuk listesi: en çok kullanılan N öğe.
function rankList(rows, { total, fmt = num0, limit = 10 }) {
  // İstek sayısına göre çoktan aza (eşitlikte gelen sıra korunur).
  const items = (rows || []).map((r, i) => [r, i]).sort((a, b) => (Number(b[0].value) || 0) - (Number(a[0].value) || 0) || a[1] - b[1])
    .map((x) => x[0]).slice(0, limit);
  if (!items.length) return h("div", { class: "empty", text: t("no_data") });
  const top = Math.max(1, ...items.map((r) => Number(r.value) || 0));
  const max = total || items.reduce((a, r) => a + (Number(r.value) || 0), 0) || 1;
  return h("div", { class: "rank" }, ...items.map((r, i) => {
    const v = Number(r.value) || 0;
    const share = (v / max) * 100;
    const name = (i + 1) + ". " + r.label;
    return h("div", { class: "rank-row" },
      h("div", { class: "rank-head" },
        h("span", { class: "rank-name", text: name, title: name }),
        h("span", { class: "rank-val", text: fmt(v) + " · " + share.toFixed(share < 10 ? 1 : 0) + "%" + (r.extra ? " · " + r.extra : "") })),
      h("div", { class: "rank-track" },
        h("div", { class: "rank-fill", style: "width:" + Math.max(1, (v / top) * 100).toFixed(1) + "%" })));
  }));
}

function simpleTable(headers, rows, onClick) {
  if (!rows.length) return h("div", { class: "empty", text: t("no_data") });
  const head = h("tr", {}, headers.map((x) => h("th", { text: x })));
  const body = h("tbody", {}, rows.map((r, i) => h("tr", {
    class: onClick ? "clickable" : "",
    style: onClick ? "cursor:pointer" : "",
    onclick: onClick ? () => onClick(i) : null
  }, r.map((c) => h("td", {}, c instanceof Node ? c : String(c === undefined || c === null ? "" : c))))));
  return h("div", { class: "table-wrap" }, h("table", {}, h("thead", {}, head), body));
}

// --- providers -----------------------------------------------------------

function providerIsConfigured(pv) {
  const p = (pv && pv.provider) || {};
  if (!p.base_url) return false;
  // No key needed (LM Studio and local servers), a key is stored, or the user
  // filled in a custom provider address. These are the "added" providers.
  if (p.auth_style === "none" || pv.key_present) return true;
  return p.kind === "custom";
}

async function renderProviders() {
  const __seq = navSeq;
  if (state.checkTimer) { clearTimeout(state.checkTimer); state.checkTimer = null; }
  const data = await api("/admin/api/providers");
  state.providers = (data.providers || []).map((x) => x);
  const checkData = await api("/admin/api/models/check").catch(() => ({ check: null, minutes: 0 }));
  const [healthData, modelData] = await Promise.all([
    api("/admin/api/health").catch(() => ({ health: [] })),
    api("/admin/api/models").catch(() => ({ models: [] })),
  ]);
  // Sağlayıcı → beklemedeki etkin modellerinin en geç dönüş zamanı.
  const parkedByProvider = {};
  (healthData.health || []).filter(isParked).forEach((x) => {
    const m = (modelData.models || []).find((y) => y.id === x.model_id);
    if (!m || !m.enabled) return;
    const old = parkedByProvider[m.provider_id];
    if (!old || Date.parse(x.disabled_until) > Date.parse(old)) parkedByProvider[m.provider_id] = x.disabled_until;
  });
  const working = [];
  const other = [];
  state.providers.forEach((pv, idx) => (providerIsConfigured(pv) ? working : other).push({ pv, idx }));
  const cards = working.map(({ pv, idx }) => providerCard(pv, idx, true, parkedByProvider[pv.provider.id]));
  const otherCards = other.map(({ pv, idx }) => providerCard(pv, idx, false, parkedByProvider[pv.provider.id]));
  const addForm = h("details", {
      class: "card add-provider",
      open: state.addProviderOpen || undefined,
      ontoggle: (e) => { state.addProviderOpen = e.target.open; }
    },
    h("summary", { text: t("add_provider") }),
    h("p", { class: "hint", text: t("custom_hint") }),
    h("div", { class: "grid three", style: "margin-top:12px" },
      field(t("name"), h("input", { id: "np-name", placeholder: "My compatible API" })),
      field(t("base_url"), h("input", { id: "np-base", placeholder: "https://api.example.com/v1" })),
      field(t("format"), selectEl("np-format", [["openai", "OpenAI compatible"], ["anthropic", "Anthropic compatible"]]))),
    h("div", { class: "row end", style: "margin-top:10px" },
      h("label", { class: "switch" }, h("input", { type: "checkbox", id: "np-private" }), t("allow_private")),
      h("button", { text: t("add"), onclick: addCustomProvider })));
  // --- Model kontrolü kartı (sayfanın en altında) ---
  const checkBox = h("div", { class: "card mcheck" });
  let mcScope = state.checkScope || "";
  const mcActionLabel = { delisted: "mc_a_delisted", rejected: "mc_a_rejected", reenabled: "mc_a_reenabled", added: "mc_a_added", attached: "mc_a_attached" };
  const mcActionCls = { delisted: "warn", rejected: "bad", reenabled: "ok", added: "info", attached: "info" };
  const statChip = (label, val, cls) => h("span", { class: "mc-chip " + (cls || "") }, h("b", { text: String(val) }), h("span", { text: label }));
  const paintCheck = (d) => {
    const c = d.check || {};
    const running = !!c.running;
    const hasRun = !!(c.started_at);
    const phaseLabel = { discover: "mc_ph_discover", delist: "mc_ph_delist", test: "mc_ph_test", apply: "mc_ph_apply" };
    const pct = c.total ? Math.min(100, Math.round((c.done || 0) * 100 / c.total)) : (running ? 5 : 0);
    const provSel = selectEl("", [["", t("mc_all_providers")]].concat((d.providers || []).filter((p) => p.enabled).map((p) => [p.id, p.name])), mcScope);
    provSel.style.maxWidth = "220px";
    provSel.onchange = () => { mcScope = provSel.value; state.checkScope = mcScope; };
    const run = async (mode) => {
      if (!window.confirm(t(mode === "list" ? "mc_confirm_list" : "mc_confirm_full"))) return;
      try { await api("/admin/api/models/check", "POST", { mode, provider: mcScope }); pollCheck(); }
      catch (e) { toast(e.message, "bad"); }
    };
    const cancel = async () => { try { await api("/admin/api/models/check/cancel", "POST", {}); } catch (e) { toast(e.message, "bad"); } };
    const saveSchedule = async () => {
      const el = checkBox.querySelector("#check-minutes");
      try { await api("/admin/api/models/check/schedule", "POST", { minutes: Number(el.value || 0) }); toast(t("ok"), "ok"); }
      catch (e) { toast(e.message, "bad"); }
    };
    const head = h("div", { class: "row between", style: "flex-wrap:wrap;gap:8px" },
      h("h3", { text: t("model_check") }),
      h("div", { class: "row", style: "gap:8px;flex-wrap:wrap" },
        provSel,
        running ? h("button", { class: "danger small", text: t("mc_cancel"), onclick: cancel }) : null,
        h("button", { class: "ghost", text: t("mc_run_list"), disabled: running || undefined, title: t("mc_run_list_hint"), onclick: () => run("list") }),
        h("button", { text: t("check_models"), disabled: running || undefined, title: t("mc_run_full_hint"), onclick: () => run("full") })));
    const nodes = [head, h("p", { class: "hint", text: t("check_hint") })];

    if (running) {
      nodes.push(h("div", { class: "mc-progress" },
        h("div", { class: "mc-bar" }, h("i", { style: "width:" + pct + "%" })),
        h("span", { class: "hint", text: t(phaseLabel[c.phase] || "check_running") + (c.phase === "test" ? " · " + (c.done || 0) + "/" + (c.total || 0) : "") })));
    } else if (!hasRun) {
      nodes.push(h("p", { class: "hint", text: t("check_never") }));
    } else {
      nodes.push(h("p", { class: "hint" },
        t("check_last") + ": " + when(c.finished_at) + " · " + t("mc_duration") + " " + dur(c.duration_ms) + " · " +
        t(c.mode === "list" ? "mc_mode_list" : "mc_mode_full") + " · " + t(c.trigger === "schedule" ? "mc_trig_schedule" : "mc_trig_manual") +
        (c.scope ? " · " + c.scope : "") + (c.cancelled ? " · " + t("mc_cancelled") : "")));
    }
    if (hasRun) {
      const rejected = c.failed || 0;
      nodes.push(h("div", { class: "mc-chips" },
        statChip(t("mc_s_providers"), c.providers || 0),
        statChip(t("mc_s_tested"), c.total || 0),
        statChip(t("mc_s_rejected"), rejected, rejected ? "bad" : ""),
        statChip(t("mc_s_delisted"), c.delisted || 0, c.delisted ? "warn" : ""),
        statChip(t("mc_s_reenabled"), c.reenabled || 0, c.reenabled ? "ok" : ""),
        statChip(t("mc_s_added"), c.added || 0, c.added ? "info" : ""),
        statChip(t("mc_s_attached"), c.attached || 0)));
      // Tablo, şu anki etkin sağlayıcılardan kurulur (Sağlayıcılar sayfasıyla aynı küme);
      // son kontrolde olmayan sağlayıcılar "henüz denenmedi" görünür, artık kapalı/silinenler gizlenir.
      const repBy = {};
      (c.reports || []).forEach((r) => { repBy[r.id] = r; });
      const cur = d.providers || [];
      const hidden = (c.reports || []).filter((r) => !cur.some((p) => p.id === r.id)).length;
      const dash = h("span", { class: "hint", text: "—" });
      const rows = cur.map((p) => {
        const r = repBy[p.id];
        const reasons = r ? Object.entries(r.reasons || {}).map(([k, v]) => k + " ×" + v).join(", ") : "";
        const note = r && r.error ? tag(r.error, "bad") : (r && r.issue ? tag(r.issue, "warn") : null);
        const num = (v) => (r ? String(v || 0) : "—");
        return h("tr", {},
          h("td", {}, h("strong", { text: p.name || p.id }), p.enabled ? null : tag(t("disabled"), "warn"), p.key_present ? null : tag(t("key_missing"), "warn")),
          h("td", { title: t("mc_catalog_hint"), text: p.models_enabled + "/" + p.models_total +
            (p.models_auto_disabled ? " · " + p.models_auto_disabled + " " + t("mc_auto_off") : "") +
            (p.models_manual_off ? " · " + p.models_manual_off + " " + t("mc_manual_off") : "") }),
          h("td", { text: num(r && r.listed) }),
          h("td", { text: num(r && r.added) }),
          h("td", { text: num(r && r.tested) }),
          h("td", { text: r ? String(r.ok || 0) + (r.correct ? " (" + r.correct + " ✓)" : "") : "—" }),
          h("td", { text: r && r.ok ? dur(r.avg_ms) : "—" }),
          h("td", { text: num(r && r.rejected) }),
          h("td", { text: num(r && r.transient) }),
          h("td", { text: num(r && r.delisted) }),
          h("td", {}, r ? [note, reasons ? h("div", { class: "hint", text: reasons }) : null,
              r.sample ? h("div", { class: "hint", title: t("mc_sample"), text: "↳ " + r.sample }) : null]
            : h("span", { class: "hint", text: p.enabled ? t("mc_not_checked") : t("mc_provider_off") })));
      });
      if (cur.length) {
        nodes.push(h("details", { open: state.mcProvOpen !== false || undefined, ontoggle: (e) => { state.mcProvOpen = e.target.open; } },
          h("summary", { text: t("mc_per_provider") + " (" + cur.length + ")" }),
          hidden ? h("p", { class: "hint", text: hidden + " " + t("mc_hidden_note") }) : null,
          h("div", { class: "table-wrap", style: "margin-top:6px" }, h("table", {},
            h("thead", {}, h("tr", {}, ...["mc_c_provider", "mc_c_catalog", "mc_c_listed", "mc_c_new", "mc_c_tested", "mc_c_ok", "mc_c_latency", "mc_c_rejected", "mc_c_transient", "mc_c_delisted", "mc_c_notes"].map((k) => h("th", { text: t(k) })))),
            h("tbody", {}, rows)))));
      }
      const ch = c.changes || [];
      if (ch.length) {
        nodes.push(h("details", { open: state.mcChangesOpen || undefined, ontoggle: (e) => { state.mcChangesOpen = e.target.open; } },
          h("summary", { text: t("mc_changes") + " (" + ch.length + (ch.length >= 400 ? "+" : "") + ")" }),
          h("div", { class: "mc-changes" }, ch.map((x) => h("div", { class: "mc-change" },
            tag(t(mcActionLabel[x.action] || x.action), mcActionCls[x.action] || ""),
            h("span", { class: "mc-cname", title: x.model, text: x.name || x.model }),
            h("span", { class: "hint", text: x.provider + (x.reason ? " · " + x.reason : "") }),
            x.detail ? h("span", { class: "hint", style: "flex-basis:100%;padding-left:6px", title: x.detail, text: "↳ " + x.detail }) : null)))));
      }
    }
    const hist = d.history || [];
    if (hist.length) {
      nodes.push(h("details", { open: state.mcHistOpen || undefined, ontoggle: (e) => { state.mcHistOpen = e.target.open; } },
        h("summary", { text: t("mc_history") + " (" + hist.length + ")" }),
        h("div", { class: "table-wrap", style: "margin-top:6px" }, h("table", {},
          h("thead", {}, h("tr", {}, ...["mc_h_when", "mc_h_mode", "mc_h_tested", "mc_h_rejected", "mc_h_delisted", "mc_h_reenabled", "mc_h_added", "mc_h_issues", "mc_duration"].map((k) => h("th", { text: t(k) })))),
          h("tbody", {}, hist.map((x) => h("tr", {},
            h("td", { text: when(x.started_at) + (x.trigger === "schedule" ? " ⏱" : "") }),
            h("td", { text: t(x.mode === "list" ? "mc_mode_list" : "mc_mode_full") + (x.cancelled ? " · " + t("mc_cancelled") : "") }),
            h("td", { text: String(x.tested || 0) }), h("td", { text: String(x.failed || 0) }),
            h("td", { text: String(x.delisted || 0) }), h("td", { text: String(x.reenabled || 0) }),
            h("td", { text: String(x.added || 0) }), h("td", { text: String(x.issues || 0) }),
            h("td", { text: dur(x.duration_ms) }))))))));
    }
    nodes.push(h("details", {},
      h("summary", { text: t("mc_rules") }),
      h("ul", { class: "hint mc-rules" }, ["mc_rule_1", "mc_rule_2", "mc_rule_3", "mc_rule_4", "mc_rule_5"].map((k) => h("li", { text: t(k) })))));
    nodes.push(h("div", { class: "row", style: "margin-top:8px;flex-wrap:wrap" },
      h("label", { class: "switch" }, h("input", { type: "number", id: "check-minutes", min: "0", max: "1440", value: d.minutes || 0, style: "max-width:90px" }), t("check_interval")),
      h("button", { class: "small", text: t("save"), onclick: saveSchedule }),
      h("span", { class: "hint", text: d.minutes > 0 && d.next_at ? t("mc_next") + ": " + when(d.next_at) : t("check_interval_hint") })));
    checkBox.replaceChildren(...nodes);
  };
  const pollCheck = () => {
    if (state.checkTimer) clearTimeout(state.checkTimer);
    let fails = 0;
    const tick = async () => {
      if (state.section !== "providers") { state.checkTimer = null; return; }
      try {
        const d = await api("/admin/api/models/check");
        fails = 0;
        const a = document.activeElement;
        const editing = a && checkBox.contains(a) && /^(INPUT|SELECT|TEXTAREA)$/.test(a.tagName);
        const finished = d.check && !d.check.running;
        if (!editing || finished) paintCheck(d); // yazarken/seçerken alanı bozma
        if (finished) { state.checkTimer = null; toast(t("check_done"), "ok"); return; }
      } catch (_) { if (++fails >= 3) { state.checkTimer = null; return; } }
      state.checkTimer = setTimeout(tick, 1500);
    };
    state.checkTimer = setTimeout(tick, 1500);
  };
  paintCheck(checkData);
  state.refreshCheck = async () => { try { paintCheck(await api("/admin/api/models/check")); } catch (_) {} };
  if (checkData.check && checkData.check.running) pollCheck();

  const otherBlock = other.length
    ? h("details", {
        class: "provider-more",
        open: state.providerMoreOpen || undefined,
        ontoggle: (e) => { state.providerMoreOpen = e.target.open; }
      },
      h("summary", { text: t("providers_other") + " (" + other.length + ")" }),
      h("div", { class: "grid", style: "gap:14px;margin-top:12px" }, ...otherCards))
    : null;
  setContentFor(__seq, 
    h("div", { class: "grid", style: "gap:10px" },
      h("p", { class: "hint", text: t("providers_note") }),
      h("h3", { text: t("providers_working") + (working.length ? " (" + working.length + ")" : "") }),
      working.length ? null : h("div", { class: "empty", text: t("providers_none_working") }),
      ...cards,
      otherBlock,
      addForm,
      checkBox));
}

function providerCard(pv, idx, showDelete, parked) {
  const p = pv.provider;
  // LM Studio anahtarsızdır ama ağdaki Magnitude gibi bir sunucu anahtar isteyebilir: kutu isteğe bağlı gösterilir.
  const optKey = p.auth_style === "none" && p.kind === "lmstudio";
  const noKey = p.auth_style === "none" && !optKey;
  const keyLine = (noKey || (optKey && !pv.key_present))
    ? h("span", { class: "tag ok", text: t("no_key_needed") })
    : pv.key_present
      ? h("span", { class: "tag ok", text: pv.key_source + (pv.key_hint ? " · " + pv.key_hint : "") })
      : h("span", { class: "tag bad", text: t("key_missing") });
  const keyInput = h("input", { type: "password", placeholder: t("api_key"), autocomplete: "off" });
  const origBase = p.base_url || "";
  const baseInput = h("input", { value: origBase });
  const envInput = h("input", { value: p.env_var || "", placeholder: p.id === "openai" ? "OPENAI_API_KEY" : p.id === "google" ? "GEMINI_API_KEY" : "" });
  const serversInput = h("input", { value: (p.servers || []).join(", "), placeholder: "provider-a, provider-b" });
  const enabled = h("input", { type: "checkbox", checked: p.enabled });
  const privateBox = h("input", { type: "checkbox", checked: p.allow_private });
  const autoAddBox = h("input", { type: "checkbox", checked: !p.no_auto_add });
  const billSel = selectEl("", [["", t("billing_auto")], ["free", t("billing_free")], ["subscription", t("billing_opt_subscription")], ["credit", t("billing_opt_credit")]],
    p.billing || (p.subscription ? "subscription" : ""));
  const sessionInput = h("input", { value: p.session_header || "" });
  const status = h("span", { class: "hint" });
  const persist = async () => {
    const form = {
      base_url: baseInput.value.trim(), env_var: envInput.value.trim(),
      servers: serversInput.value.split(",").map((x) => x.trim()).filter(Boolean),
      enabled: enabled.checked, allow_private: privateBox.checked, no_auto_add: !autoAddBox.checked,
      session_header: sessionInput.value.trim()
    };
    if (p.kind !== "claudecode") {
      form.billing = billSel.value;
      form.subscription = billSel.value === "subscription";
    }
    // Yalnız bu kartta değiştirilen alanlar yazılır.
    const same = (a, b) => String(a || "") === String(b || "");
    await saveProvider(p, Object.fromEntries(Object.entries(form).filter(([k, v]) => !same(v, p[k]))));
  };
  // Kutuya yazılıp "Anahtar kaydet"e basılmamış anahtar, sınamadan ÖNCE kaydedilir: yoksa
  // sınama anahtarsız gider ve anahtar isteyen sunucu (ör. ağdaki Magnitude) 401 döner.
  // Kutu yalnız işlem başarıyla bitince boşaltılır (yeniden denemede aynı anahtar yine gider).
  const saveTypedKey = async () => {
    const k = keyInput.value.trim();
    if (noKey || !k) return;
    await api("/admin/api/providers/" + encodeURIComponent(p.id) + "/key", "POST", { api_key: k });
    keyLine.className = "tag ok"; keyLine.textContent = t("key_saved");
  };
  // Etkin kutusu yalnız "enabled" alanını yazar; düzenlenmemiş adres/anahtar alanlarını sunucuya göndermez.
  enabled.addEventListener("change", async () => {
    const was = p.enabled;
    try {
      if (enabled.checked) await saveTypedKey();
      // Özel sağlayıcıyı açarken adres onayı gerekir: önce kayıtlı adresi sına.
      if (enabled.checked && p.kind === "custom") {
        await api("/admin/api/providers/" + encodeURIComponent(p.id) + "/test", "POST", { base_url: p.base_url, allow_private: p.allow_private });
      }
      await saveProvider(p, { enabled: enabled.checked });
      keyInput.value = "";
      toast(t("ok"), "ok"); if (state.refreshCheck) state.refreshCheck();
    } catch (e) { p.enabled = was; enabled.checked = was; toast(e.message, "bad"); }
  });
  const saveBtn = h("button", { class: "small", text: t("save"), onclick: async () => {
    try {
      // Özel sağlayıcıda yeni adres önce sınanıp onaylanmalı; Kaydet bunu kendisi yapar.
      const nb = baseInput.value.trim();
      await saveTypedKey();
      if (p.kind === "custom" && enabled.checked && nb.replace(/\/+$/, "") !== (origBase || "").replace(/\/+$/, "")) {
        await api("/admin/api/providers/" + encodeURIComponent(p.id) + "/test", "POST", { base_url: nb, allow_private: privateBox.checked });
      }
      await persist();
      keyInput.value = "";
      state.providerOpen[p.id] = true;
      toast(t("ok"), "ok"); await renderProviders();
    }
    catch (e) { autoAddBox.checked = !p.no_auto_add; toast(e.message, "bad"); }
  }});
  const testBtn = h("button", { class: "ghost small", text: t("test"), onclick: async () => {
    status.textContent = "…"; status.className = "hint";
    try {
      await saveTypedKey();
      const r = await api("/admin/api/providers/" + encodeURIComponent(p.id) + "/test", "POST",
        { base_url: baseInput.value.trim(), allow_private: privateBox.checked });
      keyInput.value = "";
      const changed = baseInput.value.trim().replace(/\/+$/, "") !== (origBase || "").replace(/\/+$/, "");
      status.textContent = t("test_result") + ": OK · " + r.latency_ms + "ms" +
        (r.models_added ? " · " + r.models_added + " " + t("models_added") : "") +
        (changed ? " · " + t("test_save_hint") : "");
      status.className = "hint ok";
      if (r.approved) { pv.approved = true; }
    } catch (e) { status.textContent = t("test_result") + ": " + e.message; status.className = "hint bad"; }
  }});
  const saveKey = h("button", { class: "small", text: t("set_key"), onclick: async () => {
    if (!keyInput.value.trim()) return;
    try {
      await api("/admin/api/providers/" + encodeURIComponent(p.id) + "/key", "POST", { api_key: keyInput.value.trim() });
      keyInput.value = ""; state.providerOpen[p.id] = true; toast(t("key_saved"), "ok"); await renderProviders();
    } catch (e) { toast(e.message, "bad"); }
  }});
  const delKey = h("button", { class: "ghost small", text: t("clear_key"), onclick: async () => {
    try { await api("/admin/api/providers/" + encodeURIComponent(p.id) + "/key", "DELETE"); await renderProviders(); }
    catch (e) { toast(e.message, "bad"); }
  }});
  const keyRow = noKey
    ? h("p", { class: "hint", text: "No API key required for this local provider." })
    : h("div", {},
      h("div", { class: "keyrow" }, h("div", { style: "flex:1" }, keyInput), saveKey, delKey),
      optKey ? h("p", { class: "hint", text: t("key_optional_hint") }) : null);
  const body = h("div", { class: "provider-body", hidden: !state.providerOpen[p.id] },
    p.notes ? h("p", { class: "hint", text: p.notes }) : null,
    h("div", { class: "grid two" },
      field(t("base_url"), baseInput),
      field(t("key_env"), envInput)),
    p.kind === "openrouter" ? field(t("servers"), serversInput) : null,
    h("div", { class: "grid two", style: "margin-top:10px" },
      p.kind === "claudecode" ? null : field(t("billing_label"), billSel, t("billing_hint")),
      field(t("session_header_label"), sessionInput, t("session_header_hint"))),
    h("div", { class: "grid two", style: "margin-top:10px" },
      field(t("api_key") + (pv.key_present ? " · " + t("key_stored") : ""), keyRow),
      field(t("test_result"), h("div", { class: "row" }, testBtn, status))),
    h("div", { class: "row between", style: "margin-top:8px" },
      h("div", { class: "row" },
        h("label", { class: "switch" }, privateBox, t("allow_private")),
        h("label", { class: "switch", title: t("auto_add_hint") }, autoAddBox, t("auto_add_models")),
        p.source_url ? h("a", { href: safeURL(p.source_url), target: "_blank", rel: "noreferrer", text: t("source") }) : null,
        h("span", { class: "hint", text: (p.verified_at ? t("verified_at") + ": " + p.verified_at : "") })),
      saveBtn));
  const editBtn = h("button", { class: "ghost small", text: state.providerOpen[p.id] ? t("hide_details") : t("edit_details") });
  editBtn.addEventListener("click", () => {
    state.providerOpen[p.id] = !state.providerOpen[p.id];
    body.hidden = !state.providerOpen[p.id];
    editBtn.textContent = state.providerOpen[p.id] ? t("hide_details") : t("edit_details");
  });
  const delBtn = showDelete
    ? h("button", { class: "ghost small", style: "color:var(--bad)", text: t("delete"), onclick: async () => {
        if (!window.confirm(t("confirm_remove_provider"))) return;
        try {
          await api("/admin/api/providers/" + encodeURIComponent(p.id), "DELETE");
          delete state.providerOpen[p.id];
          toast(t("ok"), "ok"); await renderProviders();
        } catch (e) { toast(e.message, "bad"); }
      }})
    : null;
  return h("div", { class: "card provider-card" },
    h("div", { class: "row between provider-head" },
      h("div", { class: "row" }, h("h3", { text: p.name }), h("span", { class: "tag", text: p.kind }),
        billingTag(p),
        parked ? h("span", { class: "tag warn", title: parkedUntil(parked), text: t("parked") }) : null,
        pv.approved ? tag("approved", "ok") : null, keyLine),
      h("div", { class: "row" }, h("label", { class: "switch" }, enabled, t("enabled")), delBtn, editBtn)),
    body);
}

function field(label, input, hint) {
  return h("div", { class: "field" }, h("label", { text: label }), input, hint ? h("span", { class: "hint", text: hint }) : null);
}
function selectEl(id, options, value) {
  const s = h("select", { id });
  options.forEach(([v, label]) => s.appendChild(h("option", { value: v, text: label, selected: value === v })));
  return s;
}

// Sağlayıcı listesi bütün olarak yazılır; bu yüzden kayıttan hemen önce yeniden okunur,
// yoksa başka yerde (CLI, terminal arayüzü) yapılan ayarlar eski değerleriyle ezilirdi.
async function freshProviders() {
  return ((await api("/admin/api/providers")).providers || []).map((x) => x.provider);
}
async function saveProvider(p, changes) {
  const all = await freshProviders();
  const cur = all.find((x) => x.id === p.id);
  if (!cur) throw new Error("provider not found");
  Object.assign(cur, changes);
  await api("/admin/api/providers", "PUT", { providers: all });
  Object.assign(p, changes);
}

async function addCustomProvider() {
  const name = $("#np-name").value.trim();
  const base = $("#np-base").value.trim();
  const format = $("#np-format").value;
  const priv = $("#np-private").checked;
  if (!name || !base) { toast(t("error_generic"), "bad"); return; }
  const id = "custom-" + name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 24) + "-" + Math.floor(Math.random() * 900 + 100);
  const p = {
    id, name, kind: "custom", base_url: base, auth_style: format === "anthropic" ? "x-api-key" : "bearer",
    openai_base_url: format === "openai" ? base : "", anthropic_base_url: format === "anthropic" ? base : "",
    enabled: false, allow_private: priv, env_var: "", source_url: base, verified_at: new Date().toISOString().slice(0, 10),
    notes: "Added from the admin screen. Save, then test the connection, then enable."
  };
  try {
    const all = (await freshProviders()).concat([p]);
    await api("/admin/api/providers", "PUT", { providers: all });
    toast(t("ok"), "ok"); await renderProviders();
  } catch (e) { toast(e.message, "bad"); }
}

// --- routing -------------------------------------------------------------

async function renderRouting() {
  const __seq = navSeq;
  const [data, modelsData, provData] = await Promise.all([
    api("/admin/api/routing"),
    api("/admin/api/models"),
    api("/admin/api/providers").catch(() => ({ providers: [] })),
  ]);
  const rt = data.routing;
  state.routing = rt;
  const models = modelsData.models || [];
  state.models = models;
  const providers = (provData.providers || []).map((x) => x.provider);
  // Etkin her sağlayıcının model listesini oturumda bir kez otomatik çek
  // (katalogda bir kısmı olsa bile eksik kalanlar gelsin).
  const emptyEnabled = providers.filter((p) => p.enabled && !p.no_auto_add && !state.autoDiscoverTried.has(p.id));
  if (emptyEnabled.length) {
    emptyEnabled.forEach((p) => state.autoDiscoverTried.add(p.id));
    let added = 0;
    await Promise.all(emptyEnabled.map(async (p) => {
      try {
        const r = await api("/admin/api/providers/" + encodeURIComponent(p.id) + "/discover", "POST", {});
        added += r.added || 0;
        state.discoverInfo[p.id] = { total: r.total || 0, skipped: r.skipped || 0 };
      } catch (e) { state.discoverInfo[p.id] = { error: e.message }; }
    }));
    if (added > 0) { await renderRouting(); return; }
  }
  const copyRoutes = (list) => list.map((r) => ({ name: r.name, models: (r.models || []).slice(), mode: r.mode || "fallback", prompt: r.prompt || "", free_only: !!r.free_only }));
  const serverRoutes = copyRoutes(rt.routes || []);
  if (state.routeDraft && JSON.stringify(copyRoutes(state.routeDraft)) === JSON.stringify(serverRoutes)) { state.routeDraft = null; state.routeRenames = {}; }
  // Kaydedilmemiş taslak varsa o gösterilir; değişiklikler Kaydet'e basılana kadar sunucuya gitmez.
  const routes = state.routeDraft ? copyRoutes(state.routeDraft) : serverRoutes;
  // Adı verilen modelin yedeği ve küçük işler yönlendirmesi: değişen alanlar taslakta (state.routeRefs) durur.
  const serverRefs = { explicit_fallback_route: rt.explicit_fallback_route || "", background_route: rt.background_route || "" };
  const pruneRefs = (next) => {
    const changed = Object.entries(next).filter(([k, v]) => v !== serverRefs[k]);
    return changed.length ? Object.fromEntries(changed) : null;
  };
  state.routeRefs = pruneRefs(state.routeRefs || {});
  const refs = Object.assign({}, serverRefs, state.routeRefs);
  const dirty = !!(state.routeDraft || state.routeRefs);
  // Yeniden adlandırılan (to = yeni ad) ya da silinen (to = "") yönlendirmeyi gösteren alanları taşır.
  const movedRefs = (from, to) => Object.fromEntries(Object.entries(refs).map(([k, v]) => [k, v === from ? to : v]));
  if (!routes.some((r) => r.name === state.selectedRoute)) {
    state.selectedRoute = routes.length ? routes[0].name : "";
  }
  const selected = routes.find((r) => r.name === state.selectedRoute) || null;
  const validName = (name) => /^[\p{L}\p{N}._·& -]{1,40}$/u.test(name) && name.trim() === name;

  // Değişiklik taslağa yazılır; sunucuya yalnız Kaydet ile gider.
  const persistRoutes = async (next, select, nextRefs) => {
    if (state.routeBusy) return; // yeniden çizim bitmeden gelen ikinci tıklama eski görünümle çalışmasın
    state.routeBusy = true;
    try {
      if (select !== undefined) state.selectedRoute = select;
      const draft = copyRoutes(next);
      if (!state.routeDraft) state.routeBase = JSON.stringify(serverRoutes); // taslağın çıkış noktası
      state.routeDraft = JSON.stringify(draft) === JSON.stringify(serverRoutes) ? null : draft;
      if (!state.routeDraft) state.routeRenames = {};
      if (nextRefs) state.routeRefs = pruneRefs(nextRefs);
      await renderRouting();
    } finally { state.routeBusy = false; }
  };
  // Bu sayfada model gizlemek, geri getirmek ya da silmek sunucudaki yönlendirmeleri de değiştirir;
  // kayıtta bunun için "başka yerden değişti" sorulmasın. Daha önceki dış değişiklik yine sorulur.
  const keepingRouteBase = async (action) => {
    const read = async () => JSON.stringify(copyRoutes((await api("/admin/api/routing")).routing.routes || []));
    const clean = !!state.routeDraft && await read() === state.routeBase;
    const res = await action();
    if (clean) state.routeBase = await read();
    return res;
  };
  const saveRoutes = async () => {
    if (!state.routeDraft && !state.routeRefs) return true;
    try {
      // Kayıt bütün nesneyi yazar: güncel hâli okunur, başka yerde değişen yönlendirmeler sorulmadan ezilmez.
      const cur = (await api("/admin/api/routing")).routing;
      if (state.routeDraft && JSON.stringify(copyRoutes(cur.routes || [])) !== state.routeBase && !window.confirm(t("route_conflict"))) return false;
      // Yeniden adlandırılan yönlendirmeyi gösteren kural referanslarını da taşı.
      const ren = state.routeRenames || {};
      const fix = (n) => (Object.prototype.hasOwnProperty.call(ren, n) ? ren[n] : n);
      const rules = (cur.rules || []).map((r) => Object.assign({}, r, { primary: fix(r.primary), fallbacks: (r.fallbacks || []).map(fix) }));
      await api("/admin/api/routing", "PUT", Object.assign({}, cur, { rules, routes: state.routeDraft || cur.routes || [] }, state.routeRefs || {}));
      state.routeDraft = null; state.routeRenames = {}; state.routeRefs = null;
      toast(t("route_saved"), "ok");
      await renderRouting();
      return true;
    } catch (e) { toast(e.message, "bad"); return false; }
  };
  const discardRoutes = async () => {
    if (!window.confirm(t("route_discard_confirm"))) return;
    state.routeDraft = null; state.routeRenames = {}; state.routeRefs = null;
    await renderRouting();
  };

  const modelLabel = (m) => {
    let name = m.display_name || m.id;
    for (const p of providers) {
      const suffix = " (" + p.name + ")";
      if (name.endsWith(suffix)) { name = name.slice(0, -suffix.length); break; }
    }
    return name;
  };

  const autoCreateRoutes = async () => {
    if (!window.confirm(t("auto_routes_confirm"))) return;
    const enabledProv = new Set(providers.filter((p) => p.enabled).map((p) => p.id));
    const usable = models.filter((m) => m.enabled && enabledProv.has(m.provider_id));
    const rank = { "en-iyi": 3, "dengeli": 2, "ekonomik": 1 };
    const byQuality = (a, b) => (rank[b.quality] || 0) - (rank[a.quality] || 0);
    const isCode = (m) => /code|coder/i.test(m.id + " " + (m.display_name || ""));
    const code = usable.filter(isCode);
    const best = usable.filter((m) => m.quality === "en-iyi");
    const fast = usable.filter((m) => m.speed === "fast");
    const chat = usable.filter((m) => !isCode(m) && (m.quality === "dengeli" || m.quality === "ekonomik"));
    const uniq = (list) => Array.from(new Set(list.map((m) => m.id)));
    const groups = [
      ["auto", uniq(usable.slice().sort(byQuality))],
      ["code", uniq(code.concat(best).sort(byQuality))],
      ["chat", uniq(chat.sort(byQuality))],
      ["fast", uniq(fast)],
      ["best", uniq(best)],
    ].filter(([, ids]) => ids.length > 0);
    const next = routes.map((r) => ({ name: r.name, models: r.models.slice(), mode: r.mode || "fallback", prompt: r.prompt || "", free_only: !!r.free_only }));
    for (const [name, ids] of groups) {
      const at = next.findIndex((r) => r.name === name);
      if (at >= 0) next[at].models = ids;
      else next.push({ name, models: ids, mode: "fallback" });
    }
    await persistRoutes(next, state.selectedRoute || (next.length ? next[0].name : ""));
  };

  const priceText = (m) => {
    const p = (m && m.price) || {};
    const fmtN = (n) => {
      if (!n) return "0";
      if (n >= 1) return String(Math.round(n * 100) / 100);
      return n.toFixed(3).replace(/0+$/, "").replace(/\.$/, "");
    };
    if (!p.input_per_mtok && !p.output_per_mtok) return "—";
    return "$" + fmtN(p.input_per_mtok) + " / $" + fmtN(p.output_per_mtok);
  };

  const researchPrices = async () => {
    if (!window.confirm(t("research_confirm"))) return;
    try {
      const r = await api("/admin/api/pricing/research", "POST", {});
      const extra = (r.errors && r.errors.length) ? " · " + r.errors.length + " hata" : "";
      toast(t("research_done") + " · " + r.updated + " " + t("models_updated") + extra, "ok");
      await renderRouting();
    } catch (e) { toast(e.message, "bad"); }
  };

  // Yetenek/performans etiketi (kalite kademesi + hız).
  const capLabel = (m) => {
    if (!m) return "—";
    const q = m.quality === "en-iyi" ? t("cap_best") : m.quality === "dengeli" ? t("cap_balanced") : t("cap_economy");
    if (m.speed === "fast") return q + " · " + t("cap_fast");
    if (m.speed === "slow") return q + " · " + t("cap_slow_hint");
    return q;
  };

  // Maliyet etiketi: ücretsiz / ekonomik / normal / pahalı + en düşük fiyata "en iyi fiyat".
  const priceAvg = (m) => {
    const p = (m && m.price) || {};
    return (Number(p.input_per_mtok || 0) + Number(p.output_per_mtok || 0)) / 2;
  };
  const pricedModels = models.filter((m) => m.enabled && !m.free && priceAvg(m) > 0);
  const bestAvg = pricedModels.length ? Math.min(...pricedModels.map(priceAvg)) : null;
  const priceBucket = (m) => {
    const p = (m && m.price) || {};
    const inP = Number(p.input_per_mtok || 0);
    const outP = Number(p.output_per_mtok || 0);
    const avg = (inP + outP) / 2;
    const prov = m && providers.find((x) => x.id === m.provider_id);
    const subscription = !!m && isSubscription(prov);
    if (m && m.free) return { key: "free", label: t("price_free"), cls: "ok" };
    if (avg === 0) {
      // Kredili sağlayıcıda 0 fiyat "bilinmiyor" demektir, ücretsiz değildir.
      if (prov && costClass(m, prov) === "credit") return { key: "normal", label: t("price_credit_unknown"), cls: "warn" };
      if (subscription) return { key: "free", label: t("price_free_sub"), cls: "info" };
      return { key: "free", label: t("price_free"), cls: "ok" };
    }
    if (bestAvg !== null && avg === bestAvg) return { key: "best", label: t("price_best"), cls: "ok" };
    if (avg < 2) return { key: "cheap", label: t("price_cheap"), cls: "ok" };
    if (avg < 10) return { key: "normal", label: t("price_normal"), cls: "info" };
    return { key: "expensive", label: t("price_expensive"), cls: "warn" };
  };

  const chips = routes.map((r) => {
    const modeSel = selectEl("", [["fallback", t("mode_fallback")], ["round_robin", t("mode_round_robin")], ["random", t("mode_random")], ["balanced", t("mode_balanced")]], r.mode || "fallback");
    modeSel.style.maxWidth = "300px";
    modeSel.onchange = async () => {
      await persistRoutes(routes.map((x) => x.name === r.name ? Object.assign({}, x, { mode: modeSel.value }) : x), r.name);
    };
    const freeBox = h("input", { type: "checkbox", checked: !!r.free_only });
    freeBox.onchange = async () => {
      await persistRoutes(routes.map((x) => x.name === r.name ? Object.assign({}, x, { free_only: freeBox.checked }) : x), r.name);
    };
    return h("div", { class: "row between routing-route" + (r.name === state.selectedRoute ? " active" : "") },
      h("button", { class: (r.name === state.selectedRoute ? "" : "ghost") + " small", text: r.name,
        onclick: () => { state.selectedRoute = r.name; renderRouting(); } }),
      h("label", { class: "switch", title: t("free_only_hint") }, freeBox, t("free_only")),
      modeSel);
  });
  const refField = (key, label, none, hint) => {
    const sel = selectEl("", [["", t(none)]].concat(routes.map((r) => [r.name, r.name])), refs[key]);
    sel.style.maxWidth = "300px";
    sel.onchange = async () => { await persistRoutes(routes, undefined, Object.assign({}, refs, { [key]: sel.value })); };
    return field(t(label), sel, t(hint));
  };
  const newName = h("input", { placeholder: t("route_name_placeholder"), style: "max-width:220px" });
  const addRouteBtn = h("button", { text: t("add_route"), onclick: async () => {
    const name = newName.value.trim();
    if (!validName(name)) { toast(t("route_name_invalid"), "bad"); return; }
    if (routes.some((r) => r.name === name)) { toast(t("route_exists"), "bad"); return; }
    await persistRoutes(routes.concat([{ name, models: [] }]), name);
  }});
  const renameBtn = selected ? h("button", { class: "ghost small", text: t("rename"), onclick: async () => {
    const entered = window.prompt(t("route_new_name"), selected.name);
    if (entered === null) return;
    const name = entered.trim();
    if (!validName(name)) { toast(t("route_name_invalid"), "bad"); return; }
    if (name !== selected.name && routes.some((r) => r.name === name)) { toast(t("route_exists"), "bad"); return; }
    if (name !== selected.name) {
      state.routeRenames = state.routeRenames || {};
      const origin = Object.keys(state.routeRenames).find((k) => state.routeRenames[k] === selected.name) || selected.name;
      state.routeRenames[origin] = name;
      if (state.routeSel && state.routeSel[selected.name]) { state.routeSel[name] = state.routeSel[selected.name]; delete state.routeSel[selected.name]; }
    }
    await persistRoutes(routes.map((r) => r.name === selected.name ? Object.assign({}, r, { name }) : r), name, movedRefs(selected.name, name));
  }}) : null;
  const deleteBtn = selected ? h("button", { class: "ghost small", style: "color:var(--bad)", text: t("delete"), onclick: async () => {
    if (!window.confirm(t("confirm_delete_route"))) return;
    const next = routes.filter((r) => r.name !== selected.name);
    await persistRoutes(next, next.length ? next[0].name : "", movedRefs(selected.name, ""));
  }}) : null;

  const move = async (idx, dir) => {
    if (!selected) return;
    const j = idx + dir;
    if (j < 0 || j >= selected.models.length) return;
    const ids = selected.models.slice();
    const tmp = ids[idx];
    ids[idx] = ids[j];
    ids[j] = tmp;
    await persistRoutes(routes.map((r) => r.name === selected.name ? Object.assign({}, r, { models: ids }) : r), selected.name);
  };
  const moveToTop = async (idx) => {
    if (!selected || idx === 0) return;
    const ids = selected.models.slice();
    const [item] = ids.splice(idx, 1);
    ids.unshift(item);
    await persistRoutes(routes.map((r) => r.name === selected.name ? Object.assign({}, r, { models: ids }) : r), selected.name);
  };
  const removeAt = async (idx) => {
    if (!selected) return;
    const ids = selected.models.filter((_, i) => i !== idx);
    await persistRoutes(routes.map((r) => r.name === selected.name ? Object.assign({}, r, { models: ids }) : r), selected.name);
  };
  // Tutamaçtan (≡) sürükleyerek yeniden sıralama: basılı tut, istediğin yere götür, bırak.
  const startDrag = (e, idx, listEl) => {
    if (e.button !== undefined && e.button !== 0) return;
    e.preventDefault();
    const rows = Array.from(listEl.querySelectorAll(".route-item"));
    const row = rows[idx];
    if (!row) return;
    const handle = e.currentTarget;
    try { handle.setPointerCapture(e.pointerId); } catch (_) {}
    let target = idx;
    let lastY = e.clientY;
    row.classList.add("dragging");
    listEl.classList.add("is-dragging");
    const mark = () => {
      rows.forEach((r, i) => r.classList.remove("drop-before", "drop-after"));
      if (target === idx) return;
      rows[target].classList.add(target > idx ? "drop-after" : "drop-before");
    };
    // Hedef: imlecin altındaki satırın indeksi (sınırlara kırpılır); splice(target) bununla tutarlı.
    const calc = (y) => {
      for (let i = 0; i < rows.length; i++) {
        if (y < rows[i].getBoundingClientRect().bottom) return i;
      }
      return rows.length - 1;
    };
    let raf = 0;
    const tick = () => {
      if (!handle.isConnected) { finish(null, true); return; } // liste yeniden çizildi
      const b = listEl.getBoundingClientRect();
      const edge = 40;
      if (lastY < b.top + edge) listEl.scrollTop -= Math.ceil((b.top + edge - lastY) / 4);
      else if (lastY > b.bottom - edge) listEl.scrollTop += Math.ceil((lastY - (b.bottom - edge)) / 4);
      target = calc(lastY); mark();
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    const onMove = (ev) => { lastY = ev.clientY; };
    const finish = async (ev, cancel) => {
      cancelAnimationFrame(raf);
      handle.removeEventListener("pointermove", onMove);
      handle.removeEventListener("pointerup", onUp);
      handle.removeEventListener("pointercancel", onCancel);
      row.classList.remove("dragging");
      listEl.classList.remove("is-dragging");
      rows.forEach((r) => r.classList.remove("drop-before", "drop-after"));
      if (cancel || target === idx || !selected) return;
      const ids = selected.models.slice();
      const [item] = ids.splice(idx, 1);
      ids.splice(target, 0, item);
      await persistRoutes(routes.map((r) => r.name === selected.name ? Object.assign({}, r, { models: ids }) : r), selected.name);
    };
    const onUp = (ev) => finish(ev, false);
    const onCancel = (ev) => finish(ev, true);
    handle.addEventListener("pointermove", onMove);
    handle.addEventListener("pointerup", onUp);
    handle.addEventListener("pointercancel", onCancel);
  };
  // Rota sırasını ölçüte göre diz (kararlı sıralama; bilinmeyen değerler sona).
  const avgPrice = (m) => {
    const p = (m && !m.free && m.price) || {};
    return (Number(p.input_per_mtok || 0) + Number(p.output_per_mtok || 0)) / 2;
  };
  // Kredili sağlayıcıda fiyatı bilinmeyen model ucuz sayılmaz: fiyatlıların arkasına.
  const unknownPrice = (m) => {
    const p = providers.find((x) => x.id === m.provider_id);
    return !!p && !avgPrice(m) && costClass(m, p) === "credit" ? 1 : 0;
  };
  const SORTS = {
    cheapest: (a, b) => unknownPrice(a) - unknownPrice(b) || avgPrice(a) - avgPrice(b),
    priciest: (a, b) => avgPrice(b) - avgPrice(a),
    fastest: (a, b) => ({ fast: 0, normal: 1, slow: 2 }[a.speed] ?? 1) - ({ fast: 0, normal: 1, slow: 2 }[b.speed] ?? 1) || avgPrice(a) - avgPrice(b),
    best: (a, b) => ({ "en-iyi": 0, dengeli: 1, ekonomik: 2 }[a.quality] ?? 3) - ({ "en-iyi": 0, dengeli: 1, ekonomik: 2 }[b.quality] ?? 3) || avgPrice(a) - avgPrice(b),
  };
  const sortRoute = async (kind) => {
    if (!selected || !SORTS[kind]) return;
    const rank = new Map(selected.models.map((id, i) => [id, i]));
    const ids = selected.models.slice().sort((x, y) => {
      const a = models.find((m) => m.id === x), b = models.find((m) => m.id === y);
      if (!a || !b) return (a ? -1 : 0) - (b ? -1 : 0) || rank.get(x) - rank.get(y);
      return SORTS[kind](a, b) || rank.get(x) - rank.get(y);
    });
    await persistRoutes(routes.map((r) => r.name === selected.name ? Object.assign({}, r, { models: ids }) : r), selected.name);
  };
  // Toplu silme: seçili model kimlikleri (rota başına).
  state.routeSel = state.routeSel || {};
  const selSet = () => {
    const key = selected ? selected.name : "";
    const cur = new Set((state.routeSel[key] || []).filter((id) => selected && selected.models.includes(id)));
    state.routeSel[key] = Array.from(cur);
    return cur;
  };
  const bulkBar = h("div", { class: "row bulk-bar", style: "gap:8px;margin:6px 0" });
  const refreshBulk = () => {
    const cur = selSet();
    const n = cur.size, total = selected ? selected.models.length : 0;
    bulkBar.replaceChildren(
      h("button", { class: "ghost small", text: n === total && total ? t("select_none") : t("select_all"), onclick: () => {
        state.routeSel[selected.name] = n === total ? [] : selected.models.slice();
        document.querySelectorAll(".ri-check").forEach((c) => { c.checked = state.routeSel[selected.name].includes(c.dataset.id); });
        refreshBulk();
      } }),
      h("button", { class: "danger small", text: t("delete_selected") + " (" + n + ")", disabled: n === 0, onclick: async () => {
        const del = selSet();
        if (!del.size || !confirm(del.size + " " + t("confirm_delete_models"))) return;
        const ids = selected.models.filter((id) => !del.has(id));
        state.routeSel[selected.name] = [];
        await persistRoutes(routes.map((r) => r.name === selected.name ? Object.assign({}, r, { models: ids }) : r), selected.name);
      } }));
  };
  if (selected && selected.models.length) refreshBulk();
  const sortBox = selected && selected.models.length > 1
    ? (() => {
        const sel = selectEl("", [["", t("sort_by")], ["cheapest", t("sort_cheapest")], ["priciest", t("sort_priciest")], ["fastest", t("sort_fastest")], ["best", t("sort_best")]], "");
        sel.style.maxWidth = "200px";
        sel.onchange = async () => { const v = sel.value; sel.value = ""; if (v) await sortRoute(v); };
        return sel;
      })()
    : null;
  // İstemle doldurma: tarif yaz, seçici model tüm modellerden uygun olanları listeye ekler.
  const promptBox = (() => {
    if (!selected) return null;
    const ta = h("textarea", { rows: "3", maxlength: "4000", style: "width:100%", placeholder: t("route_prompt_ph") });
    state.routePromptDraft = state.routePromptDraft || {};
    ta.value = state.routePromptDraft[selected.name] != null ? state.routePromptDraft[selected.name] : (selected.prompt || "");
    ta.addEventListener("input", () => { state.routePromptDraft[selected.name] = ta.value; });
    const selOpts = [["", t("route_prompt_auto")]].concat(models
      .filter((m) => { const p = providers.find((x) => x.id === m.provider_id); return m.enabled && p && p.enabled && (m.provider_id === "claudecode" || m.quality !== "ekonomik"); })
      .map((m) => [m.id, modelLabel(m)]));
    const selSel = selectEl("", selOpts, "");
    selSel.style.maxWidth = "260px";
    const repl = h("input", { type: "checkbox" });
    const btn = h("button", { class: "small", text: t("route_prompt_go") });
    btn.onclick = async () => {
      const text = ta.value.trim();
      if (!text) { toast(t("route_prompt_empty"), "bad"); return; }
      if (state.routeDraft && !(await saveRoutes())) return;
      btn.disabled = true; btn.textContent = t("route_prompt_busy");
      try {
        const r = await api("/admin/api/routing/suggest", "POST", { route: selected.name, prompt: text, selector: selSel.value, replace: repl.checked });
        delete state.routePromptDraft[selected.name];
        toast((r.summary ? r.summary + " — " : "") + (r.added || []).length + " " + t("route_prompt_done") + " (" + (r.matched || 0) + " " + t("route_prompt_matched") + ")", (r.added || []).length ? "ok" : "bad");
        await renderRouting();
      } catch (e) { toast(e.message, "bad"); btn.disabled = false; btn.textContent = t("route_prompt_go"); }
    };
    return h("div", { class: "route-prompt", style: "margin:8px 0" },
      h("label", { class: "hint", text: t("route_prompt_label") }), ta,
      h("div", { class: "row", style: "gap:10px;margin-top:6px;flex-wrap:wrap" },
        btn, selSel,
        h("label", { class: "row", style: "gap:4px" }, repl, h("span", { class: "hint", text: t("route_prompt_replace") }))));
  })();
  const routeList = selected && selected.models.length
    ? h("div", { class: "route-list", "data-scroll-key": "route-list" }, selected.models.map((id, idx) => {
        const m = models.find((x) => x.id === id);
        const prov = m ? providers.find((x) => x.id === m.provider_id) : null;
        const active = !!(m && m.enabled && prov && prov.enabled);
        return h("div", { class: "route-item" },
          h("span", { class: "ri-num", text: String(idx + 1) }),
          h("span", { class: "ri-grip", title: t("drag_to_move"), text: "≡",
            onpointerdown: (e) => startDrag(e, idx, e.currentTarget.closest(".route-list")) }),
          h("span", { class: "ri-name", title: m ? m.id : id, text: m ? modelLabel(m) : id }),
          m ? tag(capLabel(m), "info") : null,
          priceBucket(m) ? tag(priceBucket(m).label, priceBucket(m).cls) : null,
          h("span", { class: "ri-price mono", text: priceText(m) }),
          active ? null : tag(t("disabled"), "warn"),
          h("span", { class: "ri-actions" },
            h("button", { class: "ghost small", title: t("move_top"), text: "⤒", disabled: idx === 0, onclick: () => moveToTop(idx) }),
            h("button", { class: "ghost small", text: "↑", disabled: idx === 0, onclick: () => move(idx, -1) }),
            h("button", { class: "ghost small", text: "↓", disabled: idx === selected.models.length - 1, onclick: () => move(idx, 1) }),
            h("button", { class: "ghost small", style: "color:var(--bad)", text: t("remove"), onclick: () => removeAt(idx) })),
          h("input", { type: "checkbox", class: "ri-check", "data-id": id, title: t("select_row"),
            checked: selSet().has(id) || undefined,
            onchange: (e) => {
              const cur = selSet();
              if (e.target.checked) cur.add(id); else cur.delete(id);
              state.routeSel[selected.name] = Array.from(cur);
              refreshBulk();
            } }));
      }))
    : h("div", { class: "empty", text: selected ? t("no_route_models") : t("select_route_first") });

  const fetchProviderModels = async (id) => {
    try {
      const r = await api("/admin/api/providers/" + encodeURIComponent(id) + "/discover", "POST", {});
      state.discoverInfo[id] = { total: r.total || 0, skipped: r.skipped || 0 };
      toast((r.added || 0) + " " + t("models_added") + (r.skipped ? " · " + r.skipped + " " + t("models_skipped") : ""), r.added || !r.skipped ? "ok" : "bad");
      await renderRouting();
    } catch (e) { state.discoverInfo[id] = { error: e.message }; toast(e.message, "bad"); await renderRouting(); }
  };
  // Boş sağlayıcının nedenini söyler: hata, atlanan model veya liste yok.
  const discoverNote = (p) => {
    const i = state.discoverInfo[p.id];
    if (i && i.error) return t("discover_failed") + ": " + i.error;
    if (i && i.total > 0 && i.skipped >= i.total) return i.total + " " + t("discover_all_skipped");
    return t("no_provider_models");
  };
  // Sağlayıcının listesinde çıkmayan bir modeli kimliğiyle elle ekler.
  const addManualModel = (p) => {
    const idIn = h("input", { placeholder: t("manual_model_ph"), style: "flex:2;min-width:180px", maxlength: "200" });
    const nameIn = h("input", { placeholder: t("manual_model_name_ph"), style: "flex:1;min-width:140px", maxlength: "200" });
    const btn = h("button", { class: "small", text: t("manual_model_add") });
    const go = async () => {
      const upstream = idIn.value.trim();
      if (!upstream) { toast(t("manual_model_empty"), "bad"); return; }
      btn.disabled = true;
      try {
        await api("/admin/api/providers/" + encodeURIComponent(p.id) + "/models", "POST", { upstream_id: upstream, display_name: nameIn.value.trim() });
        state.providerTreeOpen[p.id] = true;
        toast(upstream + " — " + t("manual_model_added"), "ok");
        await renderRouting();
      } catch (e) { toast(e.message, "bad"); btn.disabled = false; }
    };
    btn.onclick = go;
    [idIn, nameIn].forEach((el) => el.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); go(); } }));
    return h("div", { class: "row", style: "gap:6px;margin-top:8px;flex-wrap:wrap", title: t("manual_model_hint") }, idIn, nameIn, btn);
  };
  // Gizlenen modeller: kapalıdırlar, yönlendirmelerde yoktur; Geri getir açar ve eski yönlendirmelerine koyar.
  const hiddenModels = (p, list) => {
    if (!list.length) return null;
    const openMap = (state.hiddenTreeOpen = state.hiddenTreeOpen || {});
    return h("details", { class: "routing-hidden", style: "margin-top:8px", open: openMap[p.id] || undefined, ontoggle: (e) => { openMap[p.id] = e.target.open; } },
      h("summary", { class: "hint", text: t("hidden_models") + " (" + list.length + ")" }),
      h("div", { class: "grid", style: "gap:4px;margin-top:4px;grid-template-columns:minmax(0,1fr)" }, list.map((m) => h("div", { class: "routing-model" },
        h("span", { class: "rm-name", title: m.id, text: modelLabel(m) }),
        h("button", {
          class: "small", text: t("unhide_model"),
          onclick: async () => {
            try {
              const res = await keepingRouteBase(() => api("/admin/api/models/unhide", "POST", { id: m.id }));
              // Kaydedilmemiş taslak varsa model oraya da dönsün; yoksa bir sonraki Kaydet onu yeniden çıkarır.
              if (state.routeDraft) state.routeDraft = state.routeDraft.map((r) => (res.routes || []).includes(r.name) && !(r.models || []).includes(m.id) ? Object.assign({}, r, { models: (r.models || []).concat([m.id]) }) : r);
              toast(modelLabel(m) + " — " + t("model_unhidden"), "ok");
              await renderRouting();
            } catch (e) { toast(e.message, "bad"); }
          },
        }),
        // Kalıcı silme: model katalogdan çıkar, Modelleri getir geri eklemez (Elle ekle ile dönülür).
        h("button", {
          class: "small danger", text: t("delete_model_forever"),
          disabled: p.kind === "claudecode",
          title: p.kind === "claudecode" ? t("remove_model_bridge") : t("remove_model"),
          onclick: async () => {
            if (!window.confirm(modelLabel(m) + "\n\n" + t("remove_model_confirm"))) return;
            try {
              await keepingRouteBase(() => api("/admin/api/models/remove", "POST", { id: m.id }));
              toast(modelLabel(m) + " — " + t("model_removed"), "ok");
              await renderRouting();
            } catch (e) { toast(e.message, "bad"); }
          },
        })))));
  };
  const tree = providers.filter((p) => p.enabled).map((p) => {
    const ms = models.filter((m) => m.provider_id === p.id && m.enabled);
    const open = state.providerTreeOpen[p.id] !== false;
    return h("details", {
      class: "routing-provider",
      open: open || undefined,
      ontoggle: (e) => { state.providerTreeOpen[p.id] = e.target.open; },
    },
      h("summary", {},
        h("span", { class: "rp-head" },
          h("span", { class: "row" }, h("strong", { text: p.name }), h("span", { class: "tag", text: p.kind }),
            billingTag(p)),
          h("button", { class: "ghost small", text: t("fetch_models"), onclick: (e) => {
            e.preventDefault(); e.stopPropagation(); fetchProviderModels(p.id);
          }}))),
      ms.length ? h("div", { class: "grid", style: "gap:4px;margin-top:6px;grid-template-columns:minmax(0,1fr)" }, ms.map((m) => {
        const already = !!(selected && selected.models.includes(m.id));
        return h("div", { class: "routing-model" },
          h("span", { class: "rm-name", title: m.id, text: modelLabel(m) }),
          tag(capLabel(m), "info"),
          priceBucket(m) ? tag(priceBucket(m).label, priceBucket(m).cls) : null,
          h("span", { class: "hint", style: "flex:none", text: priceText(m) }),
          h("button", {
            class: "small", text: already ? "✓" : "+",
            disabled: already || !m.enabled || !p.enabled,
            title: already ? t("already_added") : t("add_to_route"),
            onclick: async () => {
              if (!selected) { toast(t("select_route_first"), "bad"); return; }
              const ids = selected.models.concat([m.id]);
              await persistRoutes(routes.map((r) => r.name === selected.name ? Object.assign({}, r, { models: ids }) : r), selected.name);
            },
          }),
          // "Ücretsiz" işareti: kredili ya da abonelikli sağlayıcıdaki ücretsiz modeli öne alır.
          m.free || !["free", "local"].includes(costClass(m, p)) ? h("button", {
            class: "small free-mark", text: "$0", "aria-pressed": m.free ? "true" : "false",
            title: t(m.free ? "unmark_free" : "mark_free"),
            onclick: async () => {
              try {
                await api("/admin/api/models/free", "POST", { id: m.id, free: !m.free });
                toast(modelLabel(m) + " — " + t(m.free ? "model_unmarked_free" : "model_marked_free"), "ok");
                await renderRouting();
              } catch (e) { toast(e.message, "bad"); }
            },
          }) : null,
          // Modeli gizler ve kullanıma kapatır; bütün yönlendirmelerden çıkar. Gizlenenler bölümünden geri getirilir.
          h("button", {
            class: "small danger", text: "−",
            title: t("hide_model"),
            onclick: async () => {
              try {
                await keepingRouteBase(() => api("/admin/api/models/hide", "POST", { id: m.id }));
                // Kaydedilmemiş taslakta kalan kimlik bir sonraki Kaydet'i bozmasın.
                if (state.routeDraft) state.routeDraft = state.routeDraft.map((r) => Object.assign({}, r, { models: (r.models || []).filter((id) => id !== m.id) }));
                toast(modelLabel(m) + " — " + t("model_hidden"), "ok");
                await renderRouting();
              } catch (e) { toast(e.message, "bad"); }
            },
          }));
      })) : h("div", { class: "hint" + (state.discoverInfo[p.id] && state.discoverInfo[p.id].error ? " bad" : ""), style: "margin-top:6px", text: discoverNote(p) }),
      hiddenModels(p, models.filter((m) => m.provider_id === p.id && m.hidden)),
      p.kind === "claudecode" ? null : addManualModel(p));
  });
  const treeBox = tree.length
    ? h("div", { class: "grid", "data-scroll-key": "model-tree", style: "gap:8px;padding-right:4px;grid-template-columns:minmax(0,1fr)" }, tree)
    : h("div", { class: "empty", text: t("no_data") });

  // --- Gelişmiş: eski 5x3 tablo -------------------------------------------
  const routeNames = routes.map((r) => r.name);
  const modelOpts = [["", "—"]]
    .concat(routeNames.map((n) => [n, "★ " + n + "  (yönlendirme)"]))
    .concat(models.filter((m) => m.enabled).map((m) => {
      const pv = providers.find((x) => x.id === m.provider_id);
      return [m.id, (pv ? pv.name + " / " : "") + modelLabel(m)];
    }));
  const rows = [];
  data.tasks.forEach((task) => {
    data.tiers.forEach((tier) => {
      const rule = (rt.rules || []).find((r) => r.task === task && r.tier === tier) || { primary: "", effort: "medium", fallbacks: [] };
      // Kuralın birincil modeli kapalıysa/bilinmiyorsa seçenek olarak tut; yoksa Kaydet kuralı sessizce siler.
      const optsFor = !rule.primary || modelOpts.some((o) => o[0] === rule.primary)
        ? modelOpts : modelOpts.concat([[rule.primary, rule.primary + " (" + t("disabled") + ")"]]);
      const primary = selectEl("", optsFor, rule.primary);
      const effort = selectEl("", [["low", "low"], ["medium", "medium"], ["high", "high"]], rule.effort);
      const fallbacks = h("input", { value: (rule.fallbacks || []).join(", "), placeholder: "model-a, model-b" });
      primary.dataset.task = task; primary.dataset.tier = tier; primary.dataset.kind = "primary";
      effort.dataset.task = task; effort.dataset.tier = tier; effort.dataset.kind = "effort";
      fallbacks.dataset.task = task; fallbacks.dataset.tier = tier; fallbacks.dataset.kind = "fallbacks";
      rows.push(h("tr", {}, h("td", { text: task }), h("td", { text: tier }), h("td", {}, primary), h("td", {}, effort), h("td", {}, fallbacks)));
    });
  });
  const table = h("div", { class: "table-wrap" }, h("table", {},
    h("thead", {}, h("tr", {}, [t("task"), t("tier"), t("primary"), t("effort"), t("fallbacks")].map((x) => h("th", { text: x })))),
    h("tbody", {}, rows)));
  const idleMin = h("input", { type: "number", value: rt.idle_minutes || 45 });
  const maxFb = h("input", { type: "number", value: rt.max_fallbacks || 4 });
  const sensitiveLocal = h("input", { type: "checkbox", checked: !!rt.sensitive_only_local });
  const allowModels = h("input", { value: (rt.allow_models || []).join(", "), placeholder: "boş = tümü" });
  const denyModels = h("input", { value: (rt.deny_models || []).join(", "), placeholder: "model-a, model-b" });
  const saveBtn = h("button", { text: t("save_routing"), onclick: async () => {
    const rules = [];
    document.querySelectorAll('#content [data-kind="primary"]').forEach((el) => {
      const task = el.dataset.task, tier = el.dataset.tier;
      const eff = document.querySelector('#content [data-kind="effort"][data-task="' + task + '"][data-tier="' + tier + '"]');
      const fb = document.querySelector('#content [data-kind="fallbacks"][data-task="' + task + '"][data-tier="' + tier + '"]');
      rules.push({ task, tier, primary: el.value, effort: eff.value,
        fallbacks: fb.value.split(",").map((x) => x.trim()).filter(Boolean) });
    });
    const cur = (await api("/admin/api/routing")).routing; // yönlendirmeler eski hâliyle geri yazılmasın
    const next = Object.assign({}, cur, {
      rules, idle_minutes: Number(idleMin.value),
      max_fallbacks: Number(maxFb.value),
      sensitive_only_local: sensitiveLocal.checked,
      allow_models: allowModels.value.split(",").map((x) => x.trim()).filter(Boolean),
      deny_models: denyModels.value.split(",").map((x) => x.trim()).filter(Boolean),
      routes: cur.routes || [] });
    try { await api("/admin/api/routing", "PUT", next);
      Object.assign(rt, next); // sonraki Kaydet eski kuralları geri yazmasın
      toast(t("ok"), "ok"); } catch (e) { toast(e.message, "bad"); }
  }});

  const mrows = models.map((m) => {
    const src = h("input", { value: m.source_url || "", style: "min-width:260px" });
    const ver = h("input", { value: m.verified_at || "", style: "width:110px" });
    const en = h("input", { type: "checkbox", checked: m.enabled });
    const caps = h("input", { value: (m.capabilities || []).join(", "), style: "min-width:220px" });
    const win = h("input", { type: "number", min: "0", step: "1", value: m.context_window || "", placeholder: t("context_unknown"), style: "width:120px" });
    win.dataset.model = m.id;
    win.dataset.f = "win";
    [src, ver, en, caps].forEach((x) => { x.dataset.model = m.id; });
    src.dataset.f = "src"; ver.dataset.f = "ver"; en.dataset.f = "en"; caps.dataset.f = "caps";
    return h("tr", {}, h("td", { class: "mono", text: m.id }), h("td", { text: m.quality }),
      h("td", {}, win), h("td", {}, caps), h("td", {}, src), h("td", {}, ver),
      h("td", {}, m.stale ? tag(t("stale"), "warn") : tag("OK", "ok")), h("td", {}, en));
  });
  const saveModels = h("button", { text: t("save_models"), onclick: async () => {
    const next = state.models.map((m) => {
      const get = (f) => document.querySelector('[data-model="' + m.id + '"][data-f="' + f + '"]');
      m.source_url = get("src").value.trim();
      m.verified_at = get("ver").value.trim();
      m.enabled = get("en").checked;
      m.context_window = Math.max(0, Math.round(Number(get("win").value) || 0)); // boş = bilinmiyor
      m.capabilities = get("caps").value.toLowerCase().split(/[\s,]+/).filter(Boolean);
      return m;
    });
    try { await api("/admin/api/models", "PUT", { models: next }); toast(t("ok"), "ok"); await renderRouting(); }
    catch (e) { toast(e.message, "bad"); }
  }});

  const advanced = h("details", {
    class: "card provider-more",
    open: state.routingAdvancedOpen || undefined,
    ontoggle: (e) => { state.routingAdvancedOpen = e.target.open; },
  },
    h("summary", { text: t("advanced_routing") }),
    h("div", { class: "row between", style: "margin-top:10px" }, h("p", { class: "hint", text: t("routing_hint") }), saveBtn),
    h("p", { class: "hint", text: t("rule_table_note") }),
    h("div", { class: "grid four", style: "margin-top:12px" },
      field(t("idle_minutes") || "Oturum boşta (dk)", idleMin),
      field("Azami yedek", maxFb)),
    h("div", { class: "grid two", style: "margin-top:8px" }, field("Global izin listesi", allowModels), field("Global yasak listesi", denyModels)),
    h("div", { class: "row", style: "margin-top:8px" }, h("label", { class: "switch" }, sensitiveLocal, "Hassas işler yalnız yerel")),
    h("div", { style: "margin-top:12px" }, table),
    h("div", { style: "margin-top:16px" },
      h("div", { class: "row between" }, h("h3", { text: t("nav_providers") + " / " + t("model") }), saveModels),
      h("p", { class: "hint", text: t("models_note") }),
      h("div", { class: "table-wrap", style: "margin-top:10px" },
        h("table", {}, h("thead", {}, h("tr", {}, [t("model"), t("quality"), t("context"), t("capabilities"), t("source"), t("verified_at"), t("stale"), t("enabled")].map((x) => h("th", { text: x })))),
          h("tbody", {}, mrows)))));

  setContentFor(__seq, 
    h("div", { class: "card" },
      h("div", { class: "row between" }, h("h3", { text: t("routes") })),
      h("p", { class: "hint", text: t("routes_hint") }),
      h("div", { class: "row", style: "margin-top:10px" },
        newName,
        addRouteBtn,
        h("button", { class: "ghost small", text: t("auto_create_routes"), onclick: autoCreateRoutes }),
        h("button", { class: "ghost small", text: t("research_prices"), onclick: researchPrices })),
      h("div", { class: "grid", style: "gap:6px;margin-top:10px" },
        chips.length ? chips : h("div", { class: "hint", text: t("no_routes") })),
      selected ? h("div", { class: "row", style: "margin-top:10px" },
        h("span", { class: "hint", text: t("selected_route") + ":" }),
        h("strong", { text: selected.name }),
        renameBtn, deleteBtn) : null,
      routes.some((r) => r.mode === "balanced") ? h("p", { class: "hint", style: "margin-top:8px", text: t("mode_balanced_hint") }) : null,
      h("div", { class: "grid two", style: "margin-top:12px" },
        refField("explicit_fallback_route", "explicit_fallback_label", "explicit_fallback_none", "explicit_fallback_hint"),
        refField("background_route", "background_route_label", "background_route_none", "background_route_hint"))),
    h("div", { class: "grid two", style: "margin-top:14px" },
      h("div", { class: "card" },
        h("div", { class: "row between", style: "flex-wrap:wrap;gap:8px" },
          h("div", { class: "row", style: "gap:8px" }, h("h3", { text: t("route_models") }),
            dirty ? tag(t("route_unsaved"), "warn") : null),
          h("div", { class: "row", style: "gap:8px;flex-wrap:wrap" }, sortBox,
            dirty ? h("button", { class: "ghost small", text: t("route_discard"), onclick: discardRoutes }) : null,
            h("button", { class: "small", text: t("save"), disabled: dirty ? undefined : true, onclick: saveRoutes }))),
        h("p", { class: "hint", text: t("route_models_hint") }),
        promptBox,
        selected && selected.models.length ? bulkBar : null,
        routeList),
      h("div", { class: "card" },
        h("h3", { text: t("model_tree") }),
        h("p", { class: "hint", text: t("model_tree_hint") }),
        treeBox)),
    advanced);
}

// --- requests ------------------------------------------------------------

async function renderRequests() {
  const __seq = navSeq;
  const days = 7;
  const data = await api("/admin/api/requests?limit=150&days=" + days);
  const rows = (data.requests || []).map((r) => [
    when(r.ts), statusTag(r.status), r.person_name || "owner", r.task, r.provider, r.model,
    num0(r.usage.input_tokens + r.usage.output_tokens + r.usage.cache_write_tokens + r.usage.cache_read_tokens),
    r.cache_hit ? tag(t("cache_hit"), "ok") : "—", dur(r.duration_ms),
    h("span", { class: "truncate", title: r.reason, text: r.reason })
  ]);
  setContentFor(__seq, 
    h("div", { class: "card" },
      h("div", { class: "row between" }, h("h3", { text: t("nav_requests") }),
        h("button", { class: "ghost small", text: t("refresh"), onclick: () => go("requests") })),
      h("p", { class: "hint", text: "Son 7 gün · her deneme ayrı kayıtta" }),
      simpleTable([t("time"), t("status"), t("person"), t("task"), t("provider"), t("model"), t("tokens"), t("cache"), t("duration"), t("reason")],
        rows, (i) => openRequest((data.requests || [])[i].id).catch((e) => toast(e.message, "bad"))))
  );
}

async function openRequest(id) {
  const data = await api("/admin/api/requests/" + encodeURIComponent(id));
  const r = data.request;
  const kv = h("dl", { class: "kv" });
  const add = (k, v) => { kv.appendChild(h("dt", { text: k })); kv.appendChild(h("dd", {}, v instanceof Node ? v : String(v))); };
  add("ID", h("span", { class: "mono", text: r.id }));
  add(t("time"), when(r.ts));
  add(t("status"), h("span", {}, statusTag(r.status), " · HTTP " + r.http_status));
  add(t("person"), (r.person_name || "owner") + (r.person_id ? " (" + r.person_id + ")" : ""));
  add(t("session"), r.session_id || "—");
  add(t("task") + " / " + t("tier") + " / " + t("effort"), r.task + " / " + r.tier + " / " + r.effort);
  add(t("provider") + " / " + t("model"), r.provider + " / " + r.model);
  add(t("rule"), r.rule + (r.manual ? " · " + t("manual") : ""));
  add(t("reason"), r.reason);
  add(t("tokens"), "in " + num0(r.usage.input_tokens) + " · out " + num0(r.usage.output_tokens) + " · cache write " + num0(r.usage.cache_write_tokens) + " · cache read " + num0(r.usage.cache_read_tokens));
  add(t("duration"), dur(r.duration_ms) + " · " + r.attempts + " " + t("attempts"));
  add(t("error"), r.error || "—");
  const attempts = (data.attempts || []).length
    ? h("div", { class: "table-wrap" }, h("table", {},
        h("thead", {}, h("tr", {}, [t("attempt"), t("provider"), t("model"), t("status"), t("tokens"), t("duration"), t("error_class"), t("error")].map((x) => h("th", { text: x })))),
        h("tbody", {}, (data.attempts || []).map((a) => h("tr", {},
          h("td", { text: when(a.TS || a.ts) }), h("td", { text: a.Provider || a.provider }), h("td", { text: a.Model || a.model }),
          h("td", { text: a.OK || a.ok ? t("ok") : t("error") }), h("td", { text: num0(((a.Usage||a.usage||{}).input_tokens||0) + ((a.Usage||a.usage||{}).output_tokens||0) + ((a.Usage||a.usage||{}).cache_write_tokens||0) + ((a.Usage||a.usage||{}).cache_read_tokens||0)) }),
          h("td", { text: dur(a.DurationMS || a.duration_ms) }), h("td", { text: a.ErrorClass || a.error_class }), h("td", { text: a.Error || a.error }))))))
    : h("div", { class: "empty", text: t("no_attempts") });
  const contentBtn = data.content_available ? h("button", { class: "ghost small", text: t("view_content"), onclick: async () => {
    try {
      const c = await api("/admin/api/requests/" + encodeURIComponent(id) + "/content");
      openModal(t("content"), h("pre", { class: "mono", text: JSON.stringify(c, null, 2), style: "white-space:pre-wrap" }));
    } catch (e) { toast(e.message, "bad"); }
  }}) : null;
  openModal(t("request_detail"), h("div", { class: "stack" }, kv, h("div", { class: "row" }, contentBtn), h("h3", { text: t("attempts") }), attempts));
}

async function renderLimits() {
  const __seq = navSeq;
  const data = await api("/admin/api/limits");
  const save = h("button", { text: t("save_limits"), onclick: async () => {
    const providers = [];
    document.querySelectorAll("[data-lim-provider]").forEach((card) => {
      const id = card.dataset.limProvider;
      const val = (f) => Number(card.querySelector('[data-lf="' + f + '"]').value || 0);
      providers.push({ id, rate_limit_rpm: val("rpm"), rate_limit_rpd: val("rpd"),
        rate_limit_tpm: val("tpm"), rate_limit_tpd: val("tpd"),
        monthly_token_quota: val("monthly"), max_concurrency: val("conc") });
    });
    const people = [];
    document.querySelectorAll("[data-lim-person]").forEach((card) => {
      const id = card.dataset.limPerson;
      const val = (f) => Number(card.querySelector('[data-pf="' + f + '"]').value || 0);
      people.push({ id, daily_requests: val("dreq"), monthly_requests: val("mreq"),
        daily_tokens: val("dtok"), monthly_tokens: val("mtok") });
    });
    try { await api("/admin/api/limits", "PUT", { providers, people }); toast(t("ok"), "ok"); await renderLimits(); }
    catch (e) { toast(e.message, "bad"); }
  }});
  const providers = (data.providers || []).filter((row) => row.provider.enabled).map((row) => {
    const p = row.provider, u = row.usage || {};
    const api = (row.api_reported && row.api_reported.payload) || {};
    const inp = (f, v, w) => { const x = h("input", { type: "number", value: v || 0, style: "width:" + (w || 95) + "px" }); x.dataset.lf = f; return x; };
    return h("div", { class: "card", "data-lim-provider": p.id },
      h("div", { class: "row between" },
        h("div", { class: "row" }, h("h3", { text: p.name }), tag(p.kind, ""), p.enabled ? tag(t("enabled"), "ok") : tag(t("disabled"), "")),
        h("span", { class: "hint", text: api.source ? t("api_reported") + ": " + api.source : t("local_usage") })),
      h("div", { class: "grid four", style: "margin-top:8px" },
        stat(t("requests_min"), num0(u.requests_minute)),
        stat(t("requests_day"), num0(u.requests_day)),
        stat(t("tokens_day"), num0(u.tokens_day)),
        stat(t("tokens_month_short"), num0(u.tokens_month))),
      (api.requests_remaining || api.tokens_remaining || api.requests_limit || api.tokens_limit) ? h("div", { class: "grid four", style: "margin-top:8px" },
        stat(t("remaining_requests"), num(api.requests_remaining), "limit: " + num(api.requests_limit)),
        stat(t("remaining_tokens"), num(api.tokens_remaining), "limit: " + num(api.tokens_limit)),
        stat("Reset (req)", api.requests_reset || "—", ""),
        stat("Reset (token)", api.tokens_reset || "—", "")) : null,
      h("div", { class: "grid four", style: "margin-top:12px" },
        field("RPM", inp("rpm", p.rate_limit_rpm)),
        field("RPD", inp("rpd", p.rate_limit_rpd)),
        field("TPM", inp("tpm", p.rate_limit_tpm)),
        field("TPD", inp("tpd", p.rate_limit_tpd)),
        field(t("monthly_tokens_short"), inp("monthly", p.monthly_token_quota, 120)),
        field(t("concurrency"), inp("conc", p.max_concurrency)),
        h("div", { class: "hint", text: "0 = " + t("no_limit") })));
  });
  const people = (data.people || []).map((row) => {
    const p = row.person, u = row.usage || {};
    const inp = (f, v) => { const x = h("input", { type: "number", value: v || 0, style: "width:110px" }); x.dataset.pf = f; return x; };
    return h("div", { class: "card", "data-lim-person": p.id },
      h("div", { class: "row between" }, h("h3", { text: p.name }), tag(p.kind, "")),
      h("div", { class: "grid four", style: "margin-top:8px" },
        stat(t("requests_day"), num0(u.requests_day)),
        stat(t("requests_month"), num0(u.requests_month)),
        stat(t("tokens_day"), num0(u.tokens_day)),
        stat(t("monthly_tokens_short"), num0(u.tokens_month))),
      h("div", { class: "grid four", style: "margin-top:12px" },
        field(t("daily_requests"), inp("dreq", p.daily_requests)),
        field(t("monthly_requests"), inp("mreq", p.monthly_requests)),
        field(t("daily_tokens"), inp("dtok", p.daily_tokens)),
        field(t("monthly_tokens"), inp("mtok", p.monthly_tokens)),
        h("div", { class: "hint", text: "0 = " + t("no_limit") })));
  });
  setContentFor(__seq, 
    h("div", { class: "card" },
      h("div", { class: "row between" }, h("h3", { text: t("nav_limits") }), save),
      h("p", { class: "hint", text: t("limit_note") }),
      h("p", { class: "hint", text: t("claude_note") })),
    h("div", { class: "card", style: "margin-top:14px" }, h("h3", { text: t("provider_limits") }), h("div", { class: "grid", style: "gap:12px;margin-top:10px" }, providers)),
    h("div", { class: "card", style: "margin-top:14px" }, h("h3", { text: t("person_limits") }), h("div", { class: "grid", style: "gap:12px;margin-top:10px" }, people))
  );
}

// --- sharing -------------------------------------------------------------

async function renderSharing() {
  const __seq = navSeq;
  const data = await api("/admin/api/sharing");
  state.share = data;
  const sh = data.sharing;
  const mode = selectEl("", [["off", t("off")], ["network", t("network")], ["internet", t("internet")]], sh.mode);
  const iface = h("select", {});
  iface.appendChild(h("option", { value: "", text: "—" }));
  (data.interfaces || []).forEach((i) => iface.appendChild(h("option", { value: i.name, text: i.name + " · " + i.addresses.join(", "), selected: i.name === sh.interface })));
  const cidrs = h("input", { value: (sh.allowed_cidrs || []).join(", "), placeholder: "192.168.1.0/24" });
  const hosts = h("input", { value: (sh.public_hosts || []).join(", "), placeholder: "router.example.com" });
  const autoOff = h("input", { type: "number", value: sh.auto_off_minutes });
  const tls = h("input", { type: "checkbox", checked: sh.tls_enabled });
  const cert = h("input", { value: sh.tls_cert_file || "", placeholder: "/path/cert.pem" });
  const key = h("input", { value: sh.tls_key_file || "", placeholder: "/path/key.pem" });
  const tlsFields = h("div", { class: "grid two", hidden: !tls.checked }, field("Cert", cert), field("Key", key));
  tls.addEventListener("change", () => { tlsFields.hidden = !tls.checked; });
  const tunProv = selectEl("", [["none", "none"], ["tailscale", "Tailscale Serve"], ["cloudflare", "Cloudflare Tunnel"], ["custom", "Custom"]], sh.tunnel.provider);
  const tunHost = h("input", { value: sh.tunnel.public_host || "", placeholder: "router.tailnet.ts.net" });
  const tunIdent = h("input", { type: "checkbox", checked: sh.tunnel.require_identity });
  const save = h("button", { text: t("save_sharing"), onclick: async () => {
    if (mode.value !== "off" && !confirm(t("confirm") + ": " + mode.value + "?")) return;
    try {
      await api("/admin/api/sharing", "PUT", {
        mode: mode.value, interface: iface.value,
        allowed_cidrs: cidrs.value.split(",").map((x) => x.trim()).filter(Boolean),
        public_hosts: hosts.value.split(",").map((x) => x.trim()).filter(Boolean),
        tls_enabled: tls.checked, tls_cert_file: cert.value.trim(), tls_key_file: key.value.trim(),
        auto_off_minutes: Number(autoOff.value), max_people: sh.max_people,
        tunnel: { provider: tunProv.value, public_host: tunHost.value.trim(), require_identity: tunIdent.checked, listener_port: sh.tunnel.listener_port }
      });
      toast(t("ok"), "ok"); await go("sharing");
    } catch (e) { toast(e.message, "bad"); }
  }});
  const people = await api("/admin/api/people");
  state.people = people.people || [];
  const prow = state.people.map((p) => h("tr", {},
    h("td", { text: p.name }), h("td", { text: p.kind }), h("td", {}, keyEye(p.key_prefix, personKeyFetcher(p.id), { stored: p.key_stored })),
    h("td", { text: (p.allowed_models || []).join(", ") || "all" }),
    h("td", { text: num0(p.usage?.requests_day) + " / " + (p.daily_requests ? num(p.daily_requests) : "∞") }),
    h("td", { text: num0(p.usage?.tokens_day) + " / " + (p.daily_tokens ? num(p.daily_tokens) : "∞") }),
    h("td", {}, p.disabled ? tag(t("paused"), "warn") : hasTime(p.expires_at) && new Date(p.expires_at) < new Date() ? tag(t("expired"), "bad") : tag(t("enabled"), "ok")),
    h("td", { text: p.rate_limit_per_min ? num(p.rate_limit_per_min) : "—" }), h("td", { text: p.last_used ? when(p.last_used) : "—" }),
    h("td", {}, h("div", { class: "row" },
      h("button", { class: "ghost small", text: t("invite"), onclick: () => createInvite(p.id) }),
      h("button", { class: "ghost small", text: t("reset_key"), onclick: () => p.id === "master" ? resetMaster() : resetKey(p.id) }),
      // master duraklatılamaz ve silinemez; yalnız yenilenir.
      p.id === "master" ? null : h("button", { class: "ghost small", text: p.disabled ? t("resume") : t("pause"), onclick: () => pauseKey(p.id, !!p.disabled, "sharing") }),
      p.id === "master" ? null : h("button", { class: "danger small", text: t("key_delete"), onclick: () => revokePerson(p.id) })))));
  const peopleTable = state.people.length ? h("div", { class: "table-wrap" }, h("table", {},
    h("thead", {}, h("tr", {}, [t("name"), t("kind"), t("key_prefix"), t("allowed_models"), t("request_limit"), t("token_limit"), t("status"), t("rate_limit"), t("last_used"), ""].map((x) => h("th", { text: x })))),
    h("tbody", {}, prow))) : h("div", { class: "empty", text: t("no_people") });

  const inv = await api("/admin/api/invites");
  state.invites = inv;
  const pairingRows = (inv.pairings || []).map((p) => h("tr", {},
    h("td", { text: p.DeviceName || p.device_name || p.ID || p.id }), h("td", { text: p.Status || p.status }),
    h("td", { text: (p.CreatedAt || p.created_at) ? when(p.CreatedAt || p.created_at) : "—" }),
    h("td", {}, h("div", { class: "row" },
      h("button", { class: "small", text: t("approve"), onclick: () => approvePairing(p.ID || p.id) }),
      h("button", { class: "ghost small", text: t("deny"), onclick: () => denyPairing(p.ID || p.id) })))));
  const pairTable = (inv.pairings || []).length ? h("div", { class: "table-wrap" }, h("table", {},
    h("thead", {}, h("tr", {}, ["device", t("status"), t("time"), ""].map((x) => h("th", { text: x })))),
    h("tbody", {}, pairingRows))) : h("div", { class: "empty", text: t("no_data") });

  setContentFor(__seq, 
    h("div", { class: "card" },
      h("h3", { text: t("nav_sharing") }),
      h("p", { class: "hint", text: t("sharing_warning") }),
      h("div", { class: "grid three", style: "margin-top:12px" },
        field(t("sharing_mode"), mode), field(t("interface"), iface), field(t("auto_off"), autoOff),
        field(t("allowed_cidrs"), cidrs), field(t("public_hosts"), hosts)),
      h("div", { class: "row", style: "margin-top:10px" }, h("label", { class: "switch" }, tls, t("tls"))),
      tlsFields,
      h("div", { class: "grid three", style: "margin-top:10px" },
        field(t("tunnel_provider"), tunProv), field(t("tunnel_host"), tunHost)),
      h("div", { class: "row", style: "margin-top:8px" }, h("label", { class: "switch" }, tunIdent, t("tunnel_identity"))),
      h("div", { class: "row end", style: "margin-top:12px" },
        h("button", { class: "danger", text: t("kill_all"), onclick: async () => {
          if (!confirm(t("confirm_kill"))) return;
          try { await api("/admin/api/sharing/kill", "POST", {}); await go("sharing"); } catch (e) { toast(e.message, "bad"); }
        }}), save)),
    h("div", { class: "card", style: "margin-top:14px" },
      h("div", { class: "row between" }, h("h3", { text: t("people") }), h("button", { text: t("add_person"), onclick: addPersonModal })),
      h("p", { class: "hint", text: data.active_people + " aktif anahtar · H2: anahtarsız paylaşım açılamaz" }),
      h("div", { style: "margin-top:10px" }, peopleTable)),
    h("div", { class: "grid two", style: "margin-top:14px" },
      h("div", { class: "card" }, h("h3", { text: t("pairings") }), h("p", { class: "hint", text: t("invite_hint") }), pairTable),
      h("div", { class: "card" }, h("h3", { text: t("invite") }),
        h("p", { class: "hint", text: "Kişi satırındaki 'Davet oluştur' düğmesini kullanın." }),
        h("div", { class: "table-wrap" }, h("table", {}, h("thead", {}, h("tr", {}, [t("person"), t("status"), t("time")].map((x) => h("th", { text: x })))),
          h("tbody", {}, (inv.invites || []).map((x) => h("tr", {}, h("td", { text: x.name || x.person_id }), h("td", {}, x.used ? tag("used", "") : tag("open", "ok")), h("td", { text: when(x.expires_at) }))))))))
  );
}

// Kalıcı silme (geri alınamaz). Geçici durdurmak için pauseKey kullanılır.
async function revokePerson(id) {
  if (!confirm(t("confirm_delete_api"))) return;
  try { await api("/admin/api/people/" + encodeURIComponent(id), "DELETE"); await go("sharing"); }
  catch (e) { toast(e.message, "bad"); }
}
async function resetKey(id) {
  if (!confirm(t("reset_key") + "?")) return;
  try {
    const r = await api("/admin/api/people/" + encodeURIComponent(id) + "/reset-key", "POST", {});
    openModal(t("key_once"), keyReveal(r.api_key));
    await go("sharing");
  } catch (e) { toast(e.message, "bad"); }
}
async function approvePairing(id) {
  try { await api("/admin/api/pairings/" + encodeURIComponent(id) + "/approve", "POST", {}); toast(t("ok"), "ok"); await go("sharing"); }
  catch (e) { toast(e.message, "bad"); }
}
async function denyPairing(id) {
  try { await api("/admin/api/pairings/" + encodeURIComponent(id) + "/deny", "POST", {}); await go("sharing"); }
  catch (e) { toast(e.message, "bad"); }
}

function keyReveal(key) {
  const box = h("div", { class: "stack" },
    h("p", { class: "hint", text: t("key_once") }),
    h("pre", { class: "mono codeblock", text: key }),
    h("button", { text: t("copy"), onclick: async () => { try { await navigator.clipboard.writeText(key); toast(t("copied"), "ok"); } catch (_) {} } }));
  return box;
}

function addPersonModal() {
  const name = h("input", { placeholder: "Ada" });
  const kind = selectEl("", [["person", "person"], ["app", "app"]], "person");
  const dailyReq = h("input", { type: "number", value: "0", placeholder: "0 = sınırsız" });
  const monthlyReq = h("input", { type: "number", value: "0", placeholder: "0 = sınırsız" });
  const dailyTok = h("input", { type: "number", value: "0", placeholder: "0 = sınırsız" });
  const monthlyTok = h("input", { type: "number", value: "0", placeholder: "0 = sınırsız" });
  const rate = h("input", { type: "number", value: "60" });
  const conc = h("input", { type: "number", value: "4" });
  const expiry = h("input", { type: "number", value: "30" });
  const models = h("input", { placeholder: "boş = tümü" });
  const submit = h("button", { text: t("add"), onclick: async () => {
    try {
      const r = await api("/admin/api/people", "POST", { name: name.value.trim(), kind: kind.value,
        daily_requests: Number(dailyReq.value), monthly_requests: Number(monthlyReq.value),
        daily_tokens: Number(dailyTok.value), monthly_tokens: Number(monthlyTok.value),
        rate_limit_per_min: Number(rate.value),
        max_concurrency: Number(conc.value), expires_in_days: Number(expiry.value),
        allowed_models: models.value.split(",").map((x) => x.trim()).filter(Boolean) });
      closeModal();
      openModal(t("key_once"), keyReveal(r.api_key));
      await go("sharing");
    } catch (e) { toast(e.message, "bad"); }
  }});
  openModal(t("add_person"), h("div", { class: "stack" },
    field(t("name"), name), field(t("kind"), kind),
    field(t("daily_requests"), dailyReq), field(t("monthly_requests"), monthlyReq),
    field(t("daily_tokens"), dailyTok), field(t("monthly_tokens"), monthlyTok),
    field(t("rate_limit"), rate), field(t("concurrency"), conc), field(t("expires_days"), expiry),
    field(t("allowed_models"), models), h("div", { class: "row end" }, submit)));
}

async function createInvite(personID) {
  try {
    const r = await api("/admin/api/invites", "POST", { person_id: personID, ttl_minutes: 15 });
    openModal(t("invite"), h("div", { class: "stack" },
      h("p", { class: "hint", text: t("invite_hint") }),
      h("pre", { class: "mono codeblock", text: r.link + "\n\n" + r.command }),
      h("p", { class: "hint", text: t("expires_at") || "15 dk" })));
  } catch (e) { toast(e.message, "bad"); }
}

// --- freebies ------------------------------------------------------------

async function renderFreebies() {
  const __seq = navSeq;
  const data = await api("/admin/api/freebies");
  state.freebies = data;
  const results = h("div", { class: "grid", style: "gap:14px" });
  const addBtn = h("button", { text: t("add_selected"), disabled: true, onclick: async () => {
    const ids = Array.from(results.querySelectorAll(".cand-check:checked")).map((x) => x.value);
    if (!ids.length) return;
    try {
      const r = await api("/admin/api/freebies/add", "POST", { ids });
      const ok = Object.entries(r.results || {}).filter(([, v]) => !String(v).startsWith("error")).length;
      toast(ok + " " + t("added"), "ok");
      ids.forEach((id) => {
        if (String((r.results || {})[id] || "").startsWith("error")) return;
        const box = results.querySelector('.cand-check[value="' + (window.CSS && CSS.escape ? CSS.escape(id) : id) + '"]');
        if (box) {
          box.checked = false; box.disabled = true;
          const card = box.closest('.card');
          if (card && !card.querySelector('.added-tag')) card.appendChild(h("div", { class: "row", style: "margin-top:8px" }, tag(t("added"), "ok")));
        }
      });
      addBtn.disabled = true;
      addBtn.textContent = t("add_selected");
    } catch (e) { toast(e.message, "bad"); }
  }});
  const runSearch = async () => {
    clear(results);
    results.appendChild(h("p", { class: "muted", text: t("searching_internet") }));
    try {
      const r = await api("/admin/api/freebies/search", "POST", {});
      clear(results);
      if (r.warning) results.appendChild(h("div", { class: "card" }, h("p", { class: "hint warn", text: r.warning })));
      const cands = r.candidates || [];
      if (!cands.length) {
        results.appendChild(h("div", { class: "empty", text: t("search_no_results") }));
        return;
      }
      const official = cands.filter((c) => c.kind !== "reference" && c.trust_class === "addable");
      const refs = cands.filter((c) => c.kind === "reference");
      if (official.length) {
        results.appendChild(h("h3", { text: t("official_results") }));
        official.forEach((c) => results.appendChild(searchResultCard(c, results, addBtn)));
      }
      if (refs.length) {
        results.appendChild(h("h3", { text: t("internet_results") }));
        refs.forEach((c) => results.appendChild(referenceCard(c)));
      }
    } catch (e) {
      clear(results);
      results.appendChild(h("div", { class: "empty", text: e.message }));
    }
  };
  const searchBtn = h("button", { text: t("search_button"), onclick: runSearch });
  const quotaRows = Object.entries(data.quota || {}).map(([pid, q]) => [pid, q.enabled ? t("enabled") : t("disabled"),
    q.minute_remaining, q.day_remaining, q.trains_on_data ? tag(t("free_trains"), "warn") : tag(t("free_no_train"), "ok")]);
  setContentFor(__seq, 
    h("div", { class: "card" },
      h("h3", { text: t("nav_freebies") }),
      h("p", { class: "hint", text: t("search_only_hint") }),
      h("div", { class: "row between", style: "margin-top:12px" },
        h("div", { class: "row" }, searchBtn, h("span", { class: "hint", text: t("search_no_menu") })),
        addBtn)),
    results,
    h("div", { class: "card", style: "margin-top:14px" }, h("h3", { text: t("quota") }),
      quotaRows.length ? simpleTable([t("provider"), t("status"), t("quota_minute"), t("quota_day"), t("trains_on_data")], quotaRows) : h("div", { class: "empty", text: t("no_data") }))
  );
}

function searchResultCard(c, results, addBtn) {
  const addable = c.trust_class === "addable" && c.kind !== "reference";
  const box = addable ? h("input", { type: "checkbox", class: "cand-check", value: c.id }) : null;
  const selectLabel = addable ? h("label", { class: "switch" }, box, t("select")) : tag(c.source_name || t("reference"), "info");
  if (box) {
    box.addEventListener("change", () => {
      addBtn.textContent = t("add_selected") + " (" + results.querySelectorAll(".cand-check:checked").length + ")";
      addBtn.disabled = results.querySelectorAll(".cand-check:checked").length === 0;
    });
  }
  const rows = [];
  if (c.api_base) rows.push(h("dt", { text: "API" }), h("dd", { class: "mono", text: c.api_base }));
  if (c.signup_url) rows.push(h("dt", { text: t("signup") }), h("dd", {}, h("a", { href: safeURL(c.signup_url), target: "_blank", rel: "noreferrer", text: c.signup_url })));
  if ((c.models || []).length) rows.push(h("dt", { text: t("model") }), h("dd", {}, c.models.join(", ")));
  if (c.free_rpm || c.free_rpd) rows.push(h("dt", { text: t("quota") }), h("dd", { text: (c.free_rpm || "—") + " rpm / " + (c.free_rpd || "—") + " rpd" }));
  if (c.terms_note) rows.push(h("dt", { text: t("notes") }), h("dd", { text: c.terms_note }));
  if (c.snippet) rows.push(h("dt", { text: t("summary") }), h("dd", { text: c.snippet }));
  if (c.source_url) rows.push(h("dt", { text: t("source") }), h("dd", {}, h("a", { href: safeURL(c.source_url), target: "_blank", rel: "noreferrer", text: c.source_url }), c.verified_at ? " · " + c.verified_at : ""));
  return h("div", { class: "card" },
    h("div", { class: "row between" },
      h("div", { class: "row" }, h("h3", { text: c.name }),
        addable ? tag(t("trust_addable"), "ok") : tag(t("reference"), "info"),
        c.trains_on_data ? tag(t("free_trains"), "warn") : null),
      selectLabel),
    h("p", { class: "hint", text: c.trust_reason }),
    h("dl", { class: "kv", style: "margin-top:10px" }, rows)
  );
}

function referenceCard(c) {
  return h("div", { class: "card" },
    h("div", { class: "row between" },
      h("div", { class: "row" }, h("h3", { text: c.name }), tag(c.source_name || t("reference"), "info")),
      h("a", { href: safeURL(c.source_url), target: "_blank", rel: "noreferrer", text: t("open") })),
    c.snippet ? h("p", { class: "hint", text: c.snippet }) : null,
    h("p", { class: "hint", text: c.trust_reason }));
}

function freebieCard(c) {
  const cls = c.trust_class === "addable" ? "ok" : c.trust_class === "blocked" ? "bad" : "warn";
  const label = c.trust_class === "addable" ? t("trust_addable") : c.trust_class === "blocked" ? t("trust_blocked") : t("trust_unknown");
  return h("div", { class: "card" },
    h("div", { class: "row between" },
      h("div", { class: "row" }, h("h3", { text: c.name }), tag(label, cls), c.card_required ? tag("card", "warn") : null),
      h("div", { class: "row" },
        h("button", { class: "ghost small", text: t("block"), onclick: () => blockFreebie(c.id) }),
        h("button", { class: "small", text: t("add_to_providers"), disabled: c.trust_class !== "addable" || c.status === "blocked", onclick: () => addFreebie(c.id) }))),
    h("p", { class: "hint", text: c.trust_reason }),
    h("dl", { class: "kv", style: "margin-top:10px" },
      h("dt", { text: "API" }), h("dd", { class: "mono", text: c.api_base }),
      h("dt", { text: t("signup") }), h("dd", {}, c.signup_url ? h("a", { href: safeURL(c.signup_url), target: "_blank", rel: "noreferrer", text: c.signup_url }) : "—"),
      h("dt", { text: t("model") }), h("dd", {}, (c.models || []).join(", ") || "—"),
      h("dt", { text: t("quota") }), h("dd", { text: (c.free_rpm || "—") + " rpm / " + (c.free_rpd || "—") + " rpd" }),
      h("dt", { text: t("trains_on_data") }), h("dd", {}, c.trains_on_data ? tag(t("free_trains"), "warn") : tag(t("free_no_train"), "ok")),
      h("dt", { text: t("notes") || "Not" }), h("dd", { text: c.terms_note || "—" }),
      h("dt", { text: t("source") }), h("dd", {}, h("a", { href: safeURL(c.source_url), target: "_blank", rel: "noreferrer", text: c.source_url }), " · " + c.verified_at))
  );
}

async function addFreebie(id) {
  try { const r = await api("/admin/api/freebies/" + encodeURIComponent(id) + "/add", "POST", {});
    toast(r.next, "ok"); await go("providers"); }
  catch (e) { toast(e.message, "bad"); }
}
async function blockFreebie(id) {
  try { await api("/admin/api/freebies/" + encodeURIComponent(id) + "/block", "POST", {}); await go("freebies"); }
  catch (e) { toast(e.message, "bad"); }
}

// --- playground ----------------------------------------------------------

async function renderPlayground() {
  const __seq = navSeq;
  const fmt = selectEl("", [["openai", "OpenAI Chat Completions"], ["anthropic", "Anthropic Messages"]], "openai");
  const body = h("textarea", { spellcheck: "false" });
  body.value = JSON.stringify({ model: "auto", messages: [{ role: "user", content: "Merhaba, kısaca kendini tanıt." }], max_tokens: 256 }, null, 2);
  let pgModels = [];
  try {
    const pg = await api("/admin/api/models");
    pgModels = (pg.models || []).filter((m) => m.enabled);
  } catch (_) { pgModels = []; }
  let routes = [];
  try { routes = (((await api("/admin/api/routing")).routing || {}).routes) || []; } catch (_) { routes = []; }
  const model = selectEl("", [["", "— (varsayılan)"]]
    .concat(routes.map((r) => [r.name, "★ " + r.name]))
    .concat(["auto", "auto/ekonomik", "auto/dengeli", "auto/en-iyi"].map((a) => [a, a]))
    .concat(pgModels.map((m) => [m.id, m.provider_id + " / " + m.display_name])));
  model.style.maxWidth = "360px";
  const task = selectEl("", [["", "—"], ["default", "default"], ["background", "background"], ["deep", "deep"], ["long_context", "long_context"], ["web_search", "web_search"]], "");
  const tier = selectEl("", [["", "—"], ["ekonomik", "ekonomik"], ["dengeli", "dengeli"], ["en-iyi", "en-iyi"]], "");
  const sensitive = h("input", { type: "checkbox" });
  const out = h("div", { class: "stack" });
  const run = h("button", { text: t("dry_run"), onclick: async () => {
    clear(out);
    out.appendChild(h("p", { class: "muted", text: t("loading") }));
    try {
      let parsed;
      try { parsed = JSON.parse(body.value); } catch (e) { throw new Error("body JSON: " + e.message); }
      const r = await api("/admin/api/playground", "POST", { format: fmt.value, body: parsed,
        model: model.value.trim(), task: task.value, tier: tier.value, sensitive: sensitive.checked });
      clear(out);
      const d = r.decision, m = r.model;
      out.appendChild(h("div", { class: "grid two" },
        h("div", { class: "card" },
          h("h3", { text: t("decision") }),
          h("dl", { class: "kv" },
            h("dt", { text: t("task") }), h("dd", { text: d.task }),
            h("dt", { text: t("tier") }), h("dd", { text: d.tier }),
            h("dt", { text: t("effort") }), h("dd", { text: d.effort }),
            h("dt", { text: t("model") }), h("dd", { text: d.model_id + " → " + d.upstream_id }),
            h("dt", { text: t("provider") }), h("dd", { text: d.provider }),
            h("dt", { text: t("rule") }), h("dd", { text: d.rule }),
            h("dt", { text: t("reason") }), h("dd", { text: d.reason }),
            h("dt", { text: t("pinned") }), h("dd", { text: d.pinned ? t("ok") : "—" }),
            h("dt", { text: t("manual") }), h("dd", { text: d.manual ? t("ok") : "—" }))),
        h("div", { class: "card" },
          h("h3", { text: t("usage_estimate") }),
          h("dl", { class: "kv" },
            h("dt", { text: t("input") }), h("dd", { text: d.estimate.input_tokens }),
            h("dt", { text: t("output") }), h("dd", { text: d.estimate.output_tokens }),
            h("dt", { text: t("context") }), h("dd", { text: m ? m.context_window || t("context_unknown") : "—" }),
            h("dt", { text: t("limit_status") }), h("dd", { text: t("limit_note_short") })),
          m ? h("p", { class: "hint", text: m.display_name + " · " + (m.quality || "") + " · " + (m.context_window || t("context_unknown")) }) : null)));
      if ((d.warnings || []).length) {
        out.appendChild(h("div", { class: "card" }, h("h3", { text: t("warnings") }), h("ul", {}, d.warnings.map((w) => h("li", { text: w })))));
      }
    } catch (e) { clear(out); out.appendChild(h("div", { class: "empty", text: e.message })); }
  }});
  setContentFor(__seq, 
    h("div", { class: "card" },
      h("h3", { text: t("nav_playground") }),
      h("p", { class: "hint", text: t("playground_hint") }),
      h("div", { class: "grid four", style: "margin-top:10px" }, field(t("format"), fmt), field(t("model"), model), field(t("task"), task), field(t("tier"), tier)),
      h("div", { class: "row", style: "margin-top:10px" }, h("label", { class: "switch" }, sensitive, t("sensitive")), run),
      field(t("body"), body)),
    h("div", { style: "margin-top:14px" }, out)
  );
}

// --- settings ------------------------------------------------------------

// Temayı uygular ve sunucuya kaydeder; kayıt olmazsa önceki temaya döner. Başarıyı döner.
// (Temalar sayfası ve Basit kipin tema seçicisi ortak kullanır.)
async function saveTheme(id) {
  const T = window.LLMRTheme;
  if (!T) return false;
  const prev = T.get();
  if (id === prev) return true;
  T.set(id);
  try {
    await api("/admin/api/settings", "PUT", { theme: id });
    if (state.me) state.me.theme = id;
    toast(t("theme_applied"), "ok");
    return true;
  } catch (e) {
    T.set(prev);
    if (e.message !== "login required") toast(t("theme_save_failed") + " " + e.message, "bad");
    return false;
  }
}

// Yapılandırma yedeğini indirir (sağlayıcı ve uygulama anahtarlarını içerir).
function downloadBackup() {
  const a = document.createElement("a");
  a.href = "/admin/api/config/export";
  a.download = "";
  document.body.appendChild(a);
  a.click();
  a.remove();
}

// Tema seçimi: üç kart; seçim anında uygulanır, sunucuya kaydedilir.
function renderThemes() {
  const T = window.LLMRTheme;
  const ids = (T && T.ids) || ["sinyal", "sinyal-gece", "klasik"];
  const cards = [];
  const mark = (cur) => cards.forEach((c) => {
    const on = c.dataset.themeId === cur;
    c.setAttribute("aria-pressed", on ? "true" : "false");
    c.classList.toggle("selected", on);
    c.querySelector(".theme-sel").textContent = on ? t("theme_selected") : "";
  });
  const pick = async (id) => {
    if (!T) return;
    const prev = T.get();
    if (id === prev) return;
    const ok = await saveTheme(id);
    mark(ok ? id : prev);
  };
  const thumb = (id) => h("span", { class: "theme-thumb theme-thumb--" + id, "aria-hidden": "true" },
    h("span", { class: "tt-side" }, [0, 1, 2, 3].map((i) => h("span", { class: "tt-st" + (i === 1 ? " on" : "") }))),
    h("span", { class: "tt-main" },
      h("span", { class: "tt-strip" }, [0, 1, 2, 3].map(() => h("span", {}))),
      h("span", { class: "tt-plate" }),
      h("span", { class: "tt-plate" })));
  const key = (id) => "theme_" + id.replace("-", "_");
  ids.forEach((id) => {
    cards.push(h("button", { type: "button", class: "theme-card", "data-theme-id": id, "aria-pressed": "false", onclick: () => pick(id) },
      thumb(id),
      h("span", { class: "theme-name", text: t(key(id)) }),
      h("span", { class: "theme-desc", text: t(key(id) + "_desc") }),
      h("span", { class: "theme-state" }, h("span", { class: "theme-radio" }), h("span", { class: "theme-sel" }))));
  });
  mark(T ? T.get() : "prizma");
  setContent(h("p", { class: "hint themes-intro", text: t("themes_intro") }), h("div", { class: "theme-grid" }, cards));
}

async function renderSettings() {
  const __seq = navSeq;
  const cfg = await api("/admin/api/config");
  state.cfg = cfg;
  const lang = selectEl("", [["tr", "Türkçe"], ["en", "English"]], cfg.language);
  const ret = h("input", { type: "number", value: cfg.logging.retention_days });
  const contentOn = h("input", { type: "checkbox", checked: cfg.logging.content_opt_in });
  const contentMin = h("input", { type: "number", value: cfg.logging.content_minutes });
  const contentField = field(t("content_minutes"), contentMin);
  contentField.hidden = !contentOn.checked;
  contentOn.addEventListener("change", () => { contentField.hidden = !contentOn.checked; });
  const features = {};
  const featureDefs = [
    ["response_cache", "feature_cache"], ["cache_markers", "feature_markers"], ["health_checks", "feature_health"],
    ["trim_tool_output", "feature_trim"], ["short_replies", "feature_short"], ["patience_mode", "feature_patience"],
    ["quality_signals", "feature_quality"], ["free_discovery", "feature_free"], ["local_first", "feature_local"],
    ["classifier", "feature_classifier"]
  ];
  const featureBox = h("div", { class: "checklist" }, featureDefs.map(([k, label]) => {
    features[k] = h("input", { type: "checkbox", checked: cfg.features[k] });
    return h("label", { class: "checkline" }, features[k], t(label));
  }));
  const save = h("button", { text: t("save_settings"), onclick: async () => {
    const f = {};
    Object.entries(features).forEach(([k, el]) => { f[k] = el.checked; });
    try {
      await api("/admin/api/settings", "PUT", { language: lang.value,
        logging: { retention_days: Number(ret.value), content_opt_in: contentOn.checked, content_minutes: Number(contentMin.value) },
        features: f });
      state.lang = lang.value; applyStaticI18n(); await go("settings"); toast(t("ok"), "ok");
    } catch (e) { toast(e.message, "bad"); }
  }});

  const importMode = selectEl("", [["replace", t("import_replace")], ["merge", t("import_merge")]], "replace");
  importMode.style.maxWidth = "320px";
  const cfgFile = h("input", { type: "file", accept: ".json,application/json" });
  const doExport = downloadBackup;
  const doImport = async () => {
    const f = cfgFile.files && cfgFile.files[0];
    if (!f) { toast(t("import_pick_file"), "bad"); return; }
    if (importMode.value === "replace" && !window.confirm(t("import_replace_confirm"))) return;
    try {
      const payload = JSON.parse(await f.text());
      const r = await api("/admin/api/config/import", "POST", { mode: importMode.value, payload });
      toast(t("import_done") + " · " + r.providers + " " + t("providers").toLowerCase() + " · " + r.people + " " + t("people").toLowerCase(), "ok");
      cfgFile.value = "";
      await go("settings");
    } catch (e) { toast(e.message, "bad"); }
  };
  const backupCard = h("div", { class: "card", style: "margin-top:14px" },
    h("h3", { text: t("backup_title") }),
    h("p", { class: "hint", text: t("backup_hint") }),
    h("div", { class: "row", style: "margin-top:10px" },
      h("button", { text: t("export_config"), onclick: doExport })),
    h("div", { class: "sep" }),
    h("h4", { text: t("import_config") }),
    h("p", { class: "hint", text: t("import_hint") }),
    h("div", { class: "row", style: "margin-top:8px" }, importMode, cfgFile,
      h("button", { class: "ghost", text: t("import_run"), onclick: doImport })));

  const versions = await api("/admin/api/rules/versions");
  const versionTable = (versions.versions || []).length ? h("div", { class: "table-wrap" }, h("table", {},
    h("thead", {}, h("tr", {}, ["ID", t("time"), t("notes") || "Not", ""].map((x) => h("th", { text: x })))),
    h("tbody", {}, (versions.versions || []).map((v) => h("tr", {}, h("td", { text: v.id }), h("td", { text: when(v.created_at) }),
      h("td", { text: v.note || "—" }), h("td", {}, h("button", { class: "ghost small", text: t("rollback"), onclick: () => rollback(v.id) }))))))) : h("div", { class: "empty", text: t("no_versions") });
  const fileInput = h("input", { type: "file", accept: ".json,application/json" });
  const importBtn = h("button", { class: "ghost small", text: t("rules_import"), onclick: async () => {
    const f = fileInput.files && fileInput.files[0];
    if (!f) return;
    try {
      const txt = await f.text();
      const obj = JSON.parse(txt);
      await api("/admin/api/rules/import", "POST", { routing: obj.routing || obj, note: "UI import" });
      toast(t("ok"), "ok"); await go("settings");
    } catch (e) { toast(e.message, "bad"); }
  }});
  const audit = await api("/admin/api/audit?limit=100");
  const health = await api("/admin/api/health");
  setContentFor(__seq, 
    h("div", { class: "card" },
      h("h3", { text: t("nav_settings") }),
      h("p", { class: "hint", text: t("settings_hint") }),
      h("div", { class: "grid three", style: "margin-top:12px" },
        field(t("language"), lang), field(t("retention_days"), ret)),
      h("div", { class: "row", style: "margin-top:10px" }, h("label", { class: "switch" }, contentOn, t("content_opt_in"))),
      contentField,
      h("h3", { style: "margin-top:16px", text: t("features") }), featureBox,
      h("div", { class: "row end", style: "margin-top:12px" }, save)),
    backupCard,
    h("div", { class: "card", style: "margin-top:14px" },
      h("h3", { text: t("b_password") }),
      h("div", { class: "row" }, h("button", { class: "ghost", type: "button", text: t("b_password"), onclick: passwordModal }))),
    h("div", { class: "card", style: "margin-top:14px" },
      h("h3", { text: "Sistem" }),
      h("dl", { class: "kv" },
        h("dt", { text: t("config_path") }), h("dd", { class: "mono", text: state.me.config_path }),
        h("dt", { text: t("data_dir") }), h("dd", { class: "mono", text: state.me.data_dir }),
        h("dt", { text: t("api_url") }), h("dd", { class: "mono", text: state.me.api_base }),
        h("dt", { text: t("admin_url") }), h("dd", { class: "mono", text: state.me.admin_base }),
        h("dt", { text: t("restart_note") }), h("dd", { text: "api_port=" + cfg.api_port + ", admin_port=" + cfg.admin_port }),
        h("dt", { text: "Sürüm" }), h("dd", { class: "mono", text: (state.me && state.me.version) ? state.me.version : "—" }))),
    h("div", { class: "grid two", style: "margin-top:14px" },
      h("div", { class: "card" },
        h("h3", { text: t("nav_routing") + " · " + t("rules_versions") }),
        h("div", { class: "row", style: "margin-bottom:10px" },
          h("a", { class: "ghost small", href: "/admin/api/rules/export", text: t("rules_export") }), fileInput, importBtn),
        versionTable),
      healthCard(health)),
    h("div", { class: "card", style: "margin-top:14px" }, h("h3", { text: t("audit") }),
      simpleTable([t("time"), "Actor", "Action", t("details")], (audit.audit || []).map((a) => [when(a.ts), a.actor, a.action, a.detail])))
  );
}

async function rollback(id) {
  if (!confirm(t("rollback") + " #" + id + "?")) return;
  try { await api("/admin/api/rules/rollback/" + id, "POST", {}); toast(t("ok"), "ok"); await go("settings"); }
  catch (e) { toast(e.message, "bad"); }
}

// --- modal / events ------------------------------------------------------

function openModal(title, content) {
  closeModal();
  const modal = h("div", { class: "modal" },
    h("div", { class: "row between" }, h("h3", { text: title }), h("button", { class: "ghost small", text: t("close"), onclick: closeModal })),
    h("div", { style: "margin-top:12px" }, content));
  const back = h("div", { class: "modal-backdrop", id: "modal-backdrop", onclick: (e) => { if (e.target.id === "modal-backdrop") closeModal(); } }, modal);
  document.body.appendChild(back);
}
function closeModal() { const x = $("#modal-backdrop"); if (x) x.remove(); }

let refreshTimer = null;
// Canlı yenileme: kullanıcı bir alana yazıyorsa ya da seçim yapıyorsa dokunma; içeriği silmeden çiz.
// Basit kipte tüm ekran silinip yeniden çizilmez: refreshBasic yalnız değişen kartları yerinde günceller.
function quietRefresh() {
  if (state.section === "basic") { refreshBasic(); return; }
  if (state.section !== "overview" && state.section !== "requests") return;
  const a = document.activeElement;
  if (a && /^(INPUT|TEXTAREA|SELECT)$/.test(a.tagName) && $("#content").contains(a)) return;
  go(state.section, { silent: true });
}
let eventSource = null;
function connectEvents() {
  try {
    if (eventSource) { eventSource.close(); eventSource = null; }
    const es = new EventSource("/admin/api/events");
    eventSource = es;
    const later = () => {
      clearTimeout(refreshTimer);
      refreshTimer = setTimeout(() => quietRefresh(), 800);
    };
    es.addEventListener("request", later);
    // Başka istemcinin (CLI / metin arayüzü, ikinci sekme) yaptığı değişiklikler.
    es.addEventListener("config", later);
    es.addEventListener("people", later);
    es.addEventListener("health", () => {
      if (state.section === "overview" || state.section === "basic") quietRefresh();
    });
    es.onerror = () => { /* EventSource reconnects by itself */ };
  } catch (_) {}
}

$("#login-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const err = $("#login-error");
  err.textContent = "";
  try {
    const r = await api("/admin/api/login", "POST", { password: $("#password").value });
    state.csrf = r.csrf;
    $("#password").value = "";
    await boot();
  } catch (ex) {
    if (ex.status === 409) { await showLogin(); return; } // parola henüz belirlenmemiş: kurulum formu
    err.textContent = ex.message;
  }
});

$("#setup-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const err = $("#setup-error");
  err.textContent = "";
  const pw = $("#setup-pw").value;
  if ([...pw].length < 6) { err.textContent = t("b_pw_short"); $("#setup-pw").focus(); return; }
  if (pw !== $("#setup-rep").value) { err.textContent = t("b_pw_mismatch"); $("#setup-rep").focus(); return; }
  try {
    const r = await api("/admin/api/setup", "POST", { password: pw });
    state.csrf = r.csrf;
    $("#setup-pw").value = "";
    $("#setup-rep").value = "";
    await boot();
  } catch (ex) {
    if (ex.status === 409) { await showLogin(); return; } // başkası önce belirlemiş
    err.textContent = ex.message;
  }
});

boot();
