"use strict";
// Tema seçici: ilk boyamadan önce eşzamanlı yüklenir (CSP: script-src 'self').
(function () {
  var IDS = ["sinyal", "sinyal-gece", "prizma", "klasik"];
  var KEY = "llmr_theme";
  var root = document.documentElement;

  function valid(id) { return IDS.indexOf(id) !== -1; }

  function read() {
    try {
      var v = window.localStorage.getItem(KEY);
      if (valid(v)) return v;
    } catch (_) { /* depolama kapalı olabilir */ }
    return "prizma";
  }

  function colorMeta(scheme) {
    var m = document.querySelector('meta[name="color-scheme"]');
    if (!m) {
      m = document.createElement("meta");
      m.setAttribute("name", "color-scheme");
      document.head.appendChild(m);
    }
    m.setAttribute("content", scheme);
  }

  var current = "prizma";

  function apply(id) {
    if (!valid(id)) id = "prizma";
    var theme = id === "klasik" ? "klasik" : id === "prizma" ? "prizma" : "sinyal";
    // Prizma yalnız koyu.
    var mode = id === "sinyal-gece" || id === "prizma" ? "dark" : "light";
    // Geçiş sırasında bir kare animasyonları kapat.
    root.classList.add("theme-switching");
    var links = document.querySelectorAll("link[data-theme-css]");
    // Önce yeni stili aç, sonra eskiyi kapat.
    links.forEach(function (l) { if (l.getAttribute("data-theme-css") === theme) l.disabled = false; });
    links.forEach(function (l) { if (l.getAttribute("data-theme-css") !== theme) l.disabled = true; });
    root.dataset.theme = theme;
    root.dataset.mode = mode;
    root.style.colorScheme = mode;
    colorMeta(mode);
    current = id;
    window.requestAnimationFrame(function () {
      window.requestAnimationFrame(function () { root.classList.remove("theme-switching"); });
    });
  }

  window.LLMRTheme = {
    ids: IDS.slice(),
    get: function () { return current; },
    set: function (id) {
      if (!valid(id)) return;
      apply(id);
      try { window.localStorage.setItem(KEY, id); } catch (_) { /* yoksay */ }
    }
  };

  apply(read());
})();
