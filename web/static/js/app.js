/* Kidana Mashaer dashboard — page glue.
   One filter form is the source of truth; HTMX swaps the KPIs/table, then the
   swapped #dashboard-content carries the canonical query; when it changes the
   map and charts refetch. */
(function () {
  "use strict";

  const cfg = JSON.parse(document.getElementById("app-config").textContent);
  const S = cfg.strings || {};
  const t = (k) => S[k] || k;
  const rootStyle = () => getComputedStyle(document.documentElement);
  const color = (name) => rootStyle().getPropertyValue("--kd-" + name).trim();
  const reducedMotion = () => window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  const store = {
    get(k, def) {
      try {
        const v = localStorage.getItem("kd." + k);
        return v === null ? def : JSON.parse(v);
      } catch (_) {
        return def;
      }
    },
    set(k, v) {
      try {
        localStorage.setItem("kd." + k, JSON.stringify(v));
      } catch (_) {
        /* private mode: preferences simply don't persist */
      }
    },
  };

  // Counted nouns (templates/plural.go): Arabic forms one|two|few|many|other,
  // English one|other. Arabic writes one and two as words, without the digit.
  const noun = (n, key) => {
    const f = t(key).split("|");
    if (cfg.lang !== "ar") return n === 1 ? f[0] : f[1] || f[0];
    if (f.length < 5) return f[0];
    const m = n % 100;
    return f[n === 1 ? 0 : n === 2 ? 1 : m >= 3 && m <= 10 ? 2 : m >= 11 ? 3 : 4];
  };
  const showDigit = (n) => cfg.lang !== "ar" || (n !== 1 && n !== 2);

  window.KD = { cfg, t, color, store, reducedMotion, noun, showDigit };

  // ---------------------------------------------------------------- HTMX config
  if (window.htmx) {
    htmx.config.historyCacheSize = 0; // the map canvas can't be snapshotted
    htmx.config.refreshOnHistoryMiss = true;
    htmx.config.defaultSwapStyle = "innerHTML";
    htmx.config.responseHandling = [
      { code: "204", swap: false },
      { code: "[23]..", swap: true },
      { code: "404", swap: true },
      { code: "422", swap: true },
      { code: "[45]..", swap: false, error: true },
    ];
  }

  // ---------------------------------------------------------------- Alpine stores
  document.addEventListener("alpine:init", () => {
    const prefersNight = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
    const saved = store.get("map", {});

    Alpine.store("upload", { open: false });

    // PDF report options (sections + language), remembered per browser.
    const ALL_SECTIONS = ["summary", "season", "geo", "blocks", "cats", "contractors", "bench", "esc", "channels", "hours", "slow", "method"];
    const savedReport = store.get("report", {});
    Alpine.store("report", {
      open: false,
      busy: false,
      status: "",
      scope: [],
      sec: Array.isArray(savedReport.sec) && savedReport.sec.length ? savedReport.sec.filter((s) => ALL_SECTIONS.includes(s)) : ALL_SECTIONS.slice(),
      lang: savedReport.lang || cfg.lang || "ar",
      lastFocus: null,
      show() {
        this.lastFocus = document.activeElement;
        this.scope = Array.from(document.querySelectorAll("#filter-chips .filter-chip")).map((c) => c.textContent.trim());
        const site = KD.filterValue("site");
        const tab = site && document.querySelector('.site-tab input[value="' + CSS.escape(site) + '"] + span');
        if (tab) this.scope.unshift(tab.childNodes[0].textContent.trim());
        this.status = "";
        this.open = true;
        setTimeout(() => document.querySelector("#report-dialog-title")?.closest("[role=dialog]")?.querySelector("input")?.focus(), 30);
      },
      all(on) {
        this.sec = on ? ALL_SECTIONS.slice() : [];
      },
      query() {
        const dc = document.getElementById("dashboard-content");
        const p = new URLSearchParams((dc && dc.dataset.query) || "");
        p.set("lang", this.lang);
        const ordered = ALL_SECTIONS.filter((s) => this.sec.includes(s));
        if (ordered.length && ordered.length < ALL_SECTIONS.length) p.set("sec", ordered.join(","));
        return p.toString();
      },
      href(pdf) {
        return (pdf ? "/report.pdf?" : "/report?") + this.query();
      },
      async download() {
        if (this.busy || !this.sec.length) return;
        store.set("report", { sec: this.sec, lang: this.lang });
        const btn = document.getElementById("report-download");
        this.busy = true;
        this.status = btn.dataset.busy;
        const ok = await downloadPDF(this.href(true));
        this.busy = false;
        this.status = ok ? btn.dataset.done : btn.dataset.fail;
        if (ok) setTimeout(() => (this.open = false), 900);
      },
    });
    Alpine.effect(() => {
      const r = Alpine.store("report");
      if (!r.open && r.lastFocus) {
        r.lastFocus.focus?.();
        r.lastFocus = null;
      }
    });

    Alpine.store("drawer", {
      open: false,
      lastFocus: null,
      show() {
        if (!this.open) this.lastFocus = document.activeElement;
        this.open = true;
      },
      close() {
        this.open = false;
        window.KDMap && KDMap.select(null);
        const back = this.lastFocus;
        this.lastFocus = null;
        if (back && document.contains(back)) back.focus({ preventScroll: true });
      },
    });

    Alpine.store("map", {
      night: saved.night !== undefined ? saved.night : prefersNight,
      layers: Object.assign({ heat: false, pins: true, blocks: true, places: true }, saved.layers || {}),
      heatWeight: saved.heatWeight || "count",
      pinColor: saved.pinColor || "priority",
      blockMetric: saved.blockMetric || "density",
      save() {
        store.set("map", {
          night: this.night,
          layers: this.layers,
          heatWeight: this.heatWeight,
          pinColor: this.pinColor,
          blockMetric: this.blockMetric,
        });
      },
      apply() {
        this.save();
        window.KDMap && KDMap.apply();
      },
      toggleNight() {
        this.night = !this.night;
        this.save();
        window.KDMap && KDMap.setNight(this.night);
      },
    });
  });

  // ---------------------------------------------------------------- filters
  const form = () => document.getElementById("filters");
  const CASCADE = { c1: ["c2", "c3", "c4"], c2: ["c3", "c4"], c3: ["c4"] };

  function setField(name, value) {
    const f = form();
    if (!f) return;
    const el = f.elements[name];
    if (!el) return;
    if (el instanceof RadioNodeList || (el.length && el[0] && el[0].type === "radio")) {
      Array.from(el).forEach((r) => (r.checked = r.value === value));
      return;
    }
    if (el.tagName === "SELECT" && value && !Array.from(el.options).some((o) => o.value === value)) {
      el.add(new Option(value, value));
    }
    el.disabled = false;
    el.value = value;
    (CASCADE[name] || []).forEach((child) => {
      const c = f.elements[child];
      if (c) c.value = "";
    });
  }

  /** Set several filter fields, then submit once. */
  function setFilters(obj) {
    Object.entries(obj).forEach(([k, v]) => setField(k, v == null ? "" : String(v)));
    const f = form();
    if (f) htmx.trigger(f, "submit");
  }
  KD.setFilters = setFilters;
  KD.filterValue = (name) => {
    const f = form();
    const el = f && f.elements[name];
    if (!el) return "";
    if (el.length && el[0] && el[0].type === "radio") {
      const c = Array.from(el).find((r) => r.checked);
      return c ? c.value : "";
    }
    return el.value || "";
  };

  // Changing a class level clears the levels beneath it before HTMX
  // serializes the form (capture phase runs before HTMX's bubbling listener).
  document.addEventListener(
    "change",
    (e) => {
      const el = e.target;
      if (!el.form || el.form.id !== "filters") return;
      (CASCADE[el.name] || []).forEach((child) => {
        const c = el.form.elements[child];
        if (c) c.value = "";
      });
      if (el.name === "site" && window.KDMap) {
        KDMap.flyToSite(el.value);
        lastSite = el.value;
      }
    },
    true
  );

  document.addEventListener("click", (e) => {
    const clear = e.target.closest("[data-clear-filter]");
    if (clear) {
      e.preventDefault();
      setFilters({ [clear.dataset.clearFilter]: "" });
      if (clear.dataset.clearFilter === "q") document.getElementById("f-q")?.focus();
      return;
    }
    // data-set-filter="out=ignore&fence=24h" — one-click filter changes.
    const set = e.target.closest("[data-set-filter]");
    if (set) {
      e.preventDefault();
      setFilters(Object.fromEntries(new URLSearchParams(set.dataset.setFilter)));
      return;
    }
    const phase = e.target.closest("[data-period]");
    if (phase) {
      e.preventDefault();
      setFilters({ period: phase.dataset.period, from: "", to: "" });
      return;
    }
    const fly = e.target.closest("[data-fly-lon]");
    if (fly && window.KDMap) {
      e.preventDefault();
      KDMap.flyTo(parseFloat(fly.dataset.flyLon), parseFloat(fly.dataset.flyLat), parseInt(fly.dataset.flyId, 10));
      if (window.innerWidth < 768) Alpine.store("drawer").close();
      document.getElementById("map").scrollIntoView({ behavior: reducedMotion() ? "auto" : "smooth", block: "center" });
    }
  });

  function syncPhaseButtons() {
    const period = KD.filterValue("period");
    const hasDates = KD.filterValue("from") || KD.filterValue("to");
    document.querySelectorAll("[data-period]").forEach((b) => {
      const on = b.dataset.period === period && !(b.dataset.period === "" && hasDates);
      b.setAttribute("aria-pressed", on ? "true" : "false");
      b.classList.toggle("border-gold", on);
      b.classList.toggle("bg-gold-10", on);
    });
  }

  // ---------------------------------------------------------------- refresh cycle
  // Sort/page/reset links live inside regions that are swapped out-of-band,
  // so events fired on them never bubble. Instead, every dashboard swap
  // stamps the canonical filter query on #dashboard-content; when it changes
  // the map and charts refetch.
  let lastFocusId = null;
  let lastSite = cfg.site || "";
  const mapEl = () => document.getElementById("map");

  document.body.addEventListener("htmx:beforeRequest", (e) => {
    const target = e.detail.target;
    if (target && target.id === "dashboard-content") {
      lastFocusId = document.activeElement && document.activeElement.id;
      ["dashboard-content", "ticket-table"].forEach((id) => {
        const el = document.getElementById(id);
        if (el) el.classList.add("is-refreshing");
      });
    }
    if (target && target.id === "drawer-body") {
      Alpine.store("drawer").show();
    }
  });
  document.body.addEventListener("htmx:afterRequest", (e) => {
    if (e.detail.target && e.detail.target.id === "dashboard-content" && !e.detail.successful) {
      ["dashboard-content", "ticket-table"].forEach((id) => {
        const el = document.getElementById(id);
        if (el) el.classList.remove("is-refreshing");
      });
    }
  });

  function syncFromContent() {
    const dc = document.getElementById("dashboard-content");
    if (!dc) return;
    const q = dc.dataset.query || "";
    syncPhaseButtons();
    if (q === cfg.query) return;
    cfg.query = q;
    const site = KD.filterValue("site");
    if (site !== lastSite && window.KDMap) KDMap.flyToSite(site);
    lastSite = site;
    const m = mapEl();
    if (m) m.classList.add("is-refreshing");
    Promise.allSettled([window.KDMap ? KDMap.refresh(q) : null, window.KDCharts ? KDCharts.refresh(q) : null]).then(() => {
      const m2 = mapEl();
      if (m2) m2.classList.remove("is-refreshing");
    });
  }

  document.body.addEventListener("htmx:afterSettle", () => {
    if (lastFocusId && (!document.activeElement || document.activeElement === document.body)) {
      const el = document.getElementById(lastFocusId);
      if (el) el.focus({ preventScroll: true });
    }
    lastFocusId = null;
    hijri(document);
    syncFromContent();
  });

  document.body.addEventListener("dataset-updated", () => {
    setTimeout(() => {
      const f = form();
      if (f) htmx.trigger(f, "submit");
    }, 300);
  });

  // ---------------------------------------------------------------- drawer
  KD.drawerLoaded = function () {
    Alpine.store("drawer").show();
    hijri(document.getElementById("drawer-body"));
    const title = document.getElementById("drawer-title");
    if (title) setTimeout(() => title.focus({ preventScroll: true }), 30);
    document.getElementById("drawer-body").scrollTop = 0;
  };
  KD.openTicket = function (id) {
    if (window.KDMap) KDMap.select(id);
    htmx.ajax("GET", "/partials/ticket/" + id + "?lang=" + cfg.lang, { target: "#drawer-body", swap: "innerHTML" });
  };
  KD.openBlock = function (site, block) {
    const q = "site=" + encodeURIComponent(site) + "&lang=" + cfg.lang + (cfg.query ? "&" + cfg.query : "");
    htmx.ajax("GET", "/partials/block/" + encodeURIComponent(block) + "?" + q, { target: "#drawer-body", swap: "innerHTML" });
  };

  // Keep Tab inside the open drawer.
  document.addEventListener("keydown", (e) => {
    if (e.key !== "Tab" || !window.Alpine || !Alpine.store("drawer").open) return;
    const drawer = document.getElementById("drawer");
    const nodes = Array.from(
      drawer.querySelectorAll('a[href], button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex="-1"])')
    ).filter((n) => n.offsetParent !== null);
    if (!nodes.length) return;
    const first = nodes[0];
    const last = nodes[nodes.length - 1];
    if (!drawer.contains(document.activeElement)) {
      e.preventDefault();
      first.focus();
    } else if (e.shiftKey && document.activeElement === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  });

  // ---------------------------------------------------------------- Hijri dates
  let hijriFmt;
  try {
    hijriFmt = new Intl.DateTimeFormat("en-u-ca-islamic-umalqura-nu-latn", {
      day: "2-digit",
      month: "2-digit",
      year: "numeric",
    });
  } catch (_) {
    hijriFmt = null;
  }
  function hijri(root) {
    if (!hijriFmt || !root) return;
    root.querySelectorAll("time[data-hijri]").forEach((el) => {
      const out = el.nextElementSibling;
      if (!out || !out.classList.contains("hijri") || out.textContent) return;
      const d = new Date(el.getAttribute("datetime"));
      if (isNaN(d)) return;
      const parts = Object.fromEntries(hijriFmt.formatToParts(d).map((p) => [p.type, p.value]));
      const y = (parts.year || "").replace(/\D/g, "");
      out.innerHTML = '<span class="num">' + parts.day + "/" + parts.month + "/" + y + "</span> " + (cfg.lang === "ar" ? "هـ" : "AH");
    });
  }
  KD.hijri = hijri;

  // ---------------------------------------------------------------- PDF report
  // The header link carries the live filters (re-sent out of band on every
  // filter change). Fetch it as a blob so the button can show progress; on
  // failure open the printable HTML version instead.
  /** Fetch a PDF and save it; on failure open the printable HTML. */
  async function downloadPDF(href) {
    try {
      const r = await fetch(href, { credentials: "same-origin" });
      if (!r.ok || !(r.headers.get("Content-Type") || "").includes("application/pdf")) throw new Error("HTTP " + r.status);
      const blob = await r.blob();
      const m = /filename="([^"]+)"/.exec(r.headers.get("Content-Disposition") || "");
      const url = URL.createObjectURL(blob);
      const dl = document.createElement("a");
      dl.href = url;
      dl.download = m ? m[1] : "Kidana-Mashaer-Report.pdf";
      document.body.appendChild(dl);
      dl.click();
      dl.remove();
      setTimeout(() => URL.revokeObjectURL(url), 60000);
      return true;
    } catch (err) {
      console.warn("report pdf:", err);
      window.open(href.replace("/report.pdf", "/report"), "_blank", "noopener");
      return false;
    }
  }

  // Export menu: copy-link item + arrow-key navigation between items.
  function exportMenu() {
    document.addEventListener("click", async (e) => {
      const b = e.target.closest("[data-copy-link]");
      if (!b) return;
      const status = document.querySelector("[data-report-status]");
      const url = location.href;
      try {
        await navigator.clipboard.writeText(url);
      } catch (_) {
        const ta = Object.assign(document.createElement("textarea"), { value: url });
        ta.style.position = "fixed";
        ta.style.opacity = "0";
        document.body.appendChild(ta);
        ta.select();
        document.execCommand("copy");
        ta.remove();
      }
      if (status) status.textContent = b.dataset.copyLink;
      toast(b.dataset.copyLink);
    });
    document.addEventListener("keydown", (e) => {
      const menu = e.target.closest && e.target.closest("[role=menu]");
      if (!menu || !["ArrowDown", "ArrowUp", "Home", "End"].includes(e.key)) return;
      e.preventDefault();
      const items = Array.from(menu.querySelectorAll("[role=menuitem]"));
      const i = items.indexOf(document.activeElement);
      const n = items.length;
      const next = { ArrowDown: (i + 1) % n, ArrowUp: (i - 1 + n) % n, Home: 0, End: n - 1 }[e.key];
      items[next].focus();
    });
  }

  function toast(msg) {
    let el = document.getElementById("kd-toast");
    if (!el) {
      el = document.createElement("div");
      el.id = "kd-toast";
      el.className = "toast";
      el.setAttribute("aria-hidden", "true");
      document.body.appendChild(el);
    }
    el.textContent = msg;
    el.classList.add("show");
    clearTimeout(el._t);
    el._t = setTimeout(() => el.classList.remove("show"), 2200);
  }

  // ---------------------------------------------------------------- boot
  let booted = false;
  function boot() {
    if (booted) return;
    booted = true;
    syncPhaseButtons();
    hijri(document);
    // Each part boots in isolation: a machine without WebGL still gets the
    // KPIs, charts and table.
    const safe = (fn) => {
      try {
        return fn();
      } catch (err) {
        console.error(err);
        return null;
      }
    };
    safe(() => window.KDMap && KDMap.init());
    safe(() => window.KDCharts && KDCharts.init());
    safe(exportMenu);
    const q = cfg.query || "";
    Promise.allSettled([safe(() => window.KDMap && KDMap.refresh(q)), safe(() => window.KDCharts && KDCharts.refresh(q))]);
  }
  // The map reads its layer settings from the Alpine store, so boot once
  // Alpine is up (fall back to DOMContentLoaded + 1s if Alpine failed to load).
  document.addEventListener("alpine:initialized", boot);
  document.addEventListener("DOMContentLoaded", () => setTimeout(boot, 1000));
})();
