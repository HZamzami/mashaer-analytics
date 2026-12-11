/* Kidana Mashaer report — the little the print document needs from JS:
   page numbers, Hijri dates, MapLibre snapshots (WebGL canvases print
   unreliably, so each map becomes a PNG <img> with HTML pins on top), a page
   overflow check, then window.__reportReady for the PDF renderer. */
(function () {
  "use strict";

  const body = document.body;
  const lang = body.dataset.lang === "en" ? "en" : "ar";
  const query = body.dataset.query || "";
  const STYLE = "https://basemaps.cartocdn.com/gl/positron-gl-style/style.json";
  const TILE_TIMEOUT = 25000;
  const css = (n) => getComputedStyle(document.documentElement).getPropertyValue("--kd-" + n).trim();

  // ------------------------------------------------------------ page numbers
  function paginate() {
    const pages = document.querySelectorAll(".rp-page");
    pages.forEach((p, i) => {
      p.querySelectorAll("[data-page]").forEach((e) => (e.textContent = String(i + 1)));
      p.querySelectorAll("[data-pages]").forEach((e) => (e.textContent = String(pages.length)));
    });
  }

  // ------------------------------------------------------------ Hijri dates
  function hijri() {
    let fmt;
    try {
      fmt = new Intl.DateTimeFormat(lang === "ar" ? "ar-SA-u-ca-islamic-umalqura-nu-latn" : "en-u-ca-islamic-umalqura", {
        day: "numeric",
        month: "long",
        year: "numeric",
      });
    } catch (e) {
      return;
    }
    document.querySelectorAll("[data-hijri-date]").forEach((el) => {
      const d = new Date(el.dataset.hijriDate + "T12:00:00+03:00");
      if (!isNaN(d)) el.textContent = fmt.format(d).replace(/\s?AH$/, " AH");
    });
  }

  // ------------------------------------------------------------ data
  const getJSON = (u) =>
    fetch(u, { credentials: "same-origin" }).then((r) => (r.ok ? r.json() : Promise.reject(new Error(u + " → " + r.status))));
  let blocksP = null;
  let ticketsP = null;
  const blocks = () => (blocksP = blocksP || getJSON("/api/blocks.geojson?" + query));
  const tickets = () => (ticketsP = ticketsP || getJSON("/api/tickets.geojson?" + query));
  const siteTickets = (site) => {
    const p = new URLSearchParams(query);
    p.set("site", site);
    return getJSON("/api/tickets.geojson?" + p.toString());
  };
  // Request dots for small slices, where blocks are too sparse to outline.
  function addDots(map, fc) {
    map.addSource("dots", { type: "geojson", data: fc });
    map.addLayer({
      id: "dots",
      type: "circle",
      source: "dots",
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 11, 2.2, 16, 4.5],
        "circle-color": ["case", ["==", ["get", "p"], 1], css("fail") || "#A65A4E", css("gold") || "#B59666"],
        "circle-opacity": 0.75,
        "circle-stroke-color": "#ffffff",
        "circle-stroke-width": 0.6,
      },
    });
  }
  const fitTo = (map, features, maxZoom) => {
    const bb = bboxOf(features);
    if (bb) map.fitBounds(bb, { padding: 28, duration: 0, maxZoom: maxZoom });
  };

  function bboxOf(features) {
    let w = 180, s = 90, e = -180, n = -90;
    const visit = (c) => {
      if (typeof c[0] === "number") {
        w = Math.min(w, c[0]); e = Math.max(e, c[0]);
        s = Math.min(s, c[1]); n = Math.max(n, c[1]);
      } else c.forEach(visit);
    };
    features.forEach((f) => visit(f.geometry.coordinates));
    return w <= e ? [[w, s], [e, n]] : null;
  }

  // Sequential gold ramp by request count (sqrt keeps small blocks visible).
  function densityFill(max) {
    return ["interpolate", ["linear"], ["sqrt", ["get", "ticket_count"]], 0, "#f4ede2", Math.sqrt(Math.max(1, max)) * 0.5, css("gold") || "#B59666", Math.sqrt(Math.max(1, max)), "#8c6a3a"];
  }

  function addBlocks(map, fc, filter) {
    map.addSource("blocks", { type: "geojson", data: fc });
    const max = (fc.meta && fc.meta.maxCount) || 1;
    map.addLayer({ id: "blocks-fill", type: "fill", source: "blocks", filter: filter || ["all"], paint: { "fill-color": densityFill(max), "fill-opacity": 0.85 } });
    map.addLayer({ id: "blocks-line", type: "line", source: "blocks", filter: filter || ["all"], paint: { "line-color": "#8c6a3a", "line-width": 0.6, "line-opacity": 0.7 } });
  }

  // ------------------------------------------------------------ snapshot
  function fail(el, msg) {
    const d = document.createElement("div");
    d.className = "rp-map-fail";
    d.textContent = msg || (lang === "ar" ? "تعذّر تحميل الخريطة" : "Map unavailable");
    el.appendChild(d);
  }

  function snap(el, opts) {
    return new Promise((resolve) => {
      if (!window.maplibregl) {
        fail(el);
        return resolve();
      }
      const holder = document.createElement("div");
      holder.style.cssText = "position:absolute;inset:0";
      el.appendChild(holder);
      let map;
      try {
        map = new maplibregl.Map({
          container: holder,
          style: STYLE,
          center: [opts.view.lon, opts.view.lat],
          zoom: opts.view.zoom,
          interactive: false,
          attributionControl: false,
          preserveDrawingBuffer: true,
          fadeDuration: 0,
        });
      } catch (e) {
        console.error("report map: WebGL unavailable", e);
        holder.remove();
        fail(el);
        return resolve();
      }
      let done = false;
      const finish = () => {
        if (done) return;
        done = true;
        try {
          const img = new Image();
          img.className = "rp-snap";
          img.alt = "";
          img.src = map.getCanvas().toDataURL("image/png");
          el.appendChild(img);
          if (opts.after) opts.after(map, el);
        } catch (e) {
          console.error("report map: snapshot failed", e);
          fail(el);
        }
        map.remove();
        holder.remove();
        resolve();
      };
      const timer = setTimeout(() => {
        console.warn("report map: tiles timed out; printing what loaded");
        finish();
      }, TILE_TIMEOUT);
      map.on("error", (e) => console.warn("report map:", e && e.error ? e.error.message : e));
      map.on("load", async () => {
        try {
          await opts.layers(map);
        } catch (e) {
          console.warn("report map: data", e);
        }
        map.once("idle", () => {
          clearTimeout(timer);
          finish();
        });
        map.triggerRepaint();
      });
    });
  }

  const view = (el, fallback) => {
    try {
      return JSON.parse(el.dataset.view || "null") || fallback;
    } catch (e) {
      return fallback;
    }
  };
  const ALL = { lon: 39.915, lat: 21.395, zoom: 11.6 };

  function maps() {
    const jobs = [];
    document.querySelectorAll(".rp-map[data-map]").forEach((el) => {
      const kind = el.dataset.map;
      if (kind === "overview") {
        const v = view(el, ALL);
        jobs.push(
          snap(el, {
            view: { lon: v.lon, lat: v.lat, zoom: v.zoom - 0.35 },
            layers: async (map) => {
              const [fc, tk] = await Promise.all([blocks(), tickets()]);
              addBlocks(map, fc);
              // Frame the requests in scope (a filtered slice may sit in one corner).
              fitTo(map, tk.features, 14.5);
              const n = tk.features.length || 1;
              if (n < 600) addDots(map, tk);
              map.addSource("heat", { type: "geojson", data: tk });
              map.addLayer({
                id: "heat",
                type: "heatmap",
                source: "heat",
                paint: {
                  // Light touch: a print cover, not an alarm. Low weight per
                  // request so only real concentrations reach the dark end.
                  "heatmap-weight": Math.min(1, Math.max(0.25, 1500 / n)),
                  "heatmap-radius": ["interpolate", ["linear"], ["zoom"], 10, 5, 14, 16],
                  "heatmap-intensity": 0.35,
                  "heatmap-opacity": 0.72,
                  "heatmap-color": ["interpolate", ["linear"], ["heatmap-density"], 0, "rgba(181,150,102,0)", 0.2, "rgba(218,203,179,0.55)", 0.5, "rgba(181,150,102,0.8)", 0.8, "#9a6f45", 1, css("fail") || "#A65A4E"],
                },
              });
            },
          })
        );
      } else if (kind === "site") {
        const site = el.dataset.site;
        const v = view(el, ALL);
        jobs.push(
          snap(el, {
            view: { lon: v.lon, lat: v.lat, zoom: v.zoom - 1.2 },
            layers: async (map) => {
              const [fc, tk] = await Promise.all([blocks(), siteTickets(site)]);
              const mine = fc.features.filter((f) => f.properties.site === site);
              addBlocks(map, { type: "FeatureCollection", features: mine, meta: fc.meta });
              // Few outlines → show the requests themselves, and frame them.
              if (mine.length < 8) addDots(map, tk);
              fitTo(map, mine.length >= 8 ? mine : tk.features, 15.5);
            },
          })
        );
      } else if (kind === "pins") {
        let pins = [];
        try {
          pins = JSON.parse(el.dataset.pins || "[]") || [];
        } catch (e) {}
        jobs.push(
          snap(el, {
            view: ALL,
            layers: async (map) => {
              addBlocks(map, await blocks());
              if (pins.length) {
                const lons = pins.map((p) => p.lon);
                const lats = pins.map((p) => p.lat);
                map.fitBounds([[Math.min(...lons), Math.min(...lats)], [Math.max(...lons), Math.max(...lats)]], { padding: 34, duration: 0, maxZoom: 16 });
              }
            },
            after: (map, el) => {
              // HTML pins stay vector in the PDF; drawn last-first so #1 is on top.
              pins.slice().reverse().forEach((p) => {
                const pt = map.project([p.lon, p.lat]);
                const s = document.createElement("span");
                s.className = "rp-pin num" + (p.n <= 3 ? " top" : "");
                s.style.left = pt.x + "px";
                s.style.top = pt.y + "px";
                s.textContent = String(p.n);
                el.appendChild(s);
              });
            },
          })
        );
      }
    });
    return Promise.all(jobs);
  }

  // ------------------------------------------------------------ checks
  function overflowCheck() {
    document.querySelectorAll(".rp-page").forEach((p) => {
      const b = p.querySelector(".rp-body") || p;
      if (b.scrollHeight > b.clientHeight + 1) {
        console.error("report: page " + p.id + " overflows by " + (b.scrollHeight - b.clientHeight) + "px");
      }
    });
  }

  async function boot() {
    paginate();
    hijri();
    if (window.maplibregl && maplibregl.setRTLTextPlugin && maplibregl.getRTLTextPluginStatus && maplibregl.getRTLTextPluginStatus() === "unavailable") {
      try {
        maplibregl.setRTLTextPlugin("/static/vendor/mapbox-gl-rtl-text.min.js", false);
      } catch (e) {}
    }
    const guard = new Promise((r) => setTimeout(r, 70000));
    await Promise.race([Promise.all([document.fonts ? document.fonts.ready : null, maps()]), guard]);
    overflowCheck();
    window.__reportReady = true;
    body.dataset.ready = "1";
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot);
  else boot();
})();
