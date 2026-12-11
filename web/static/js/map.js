/* Kidana Mashaer dashboard — MapLibre controller.
   Layers: heatmap (count / P1 / resolution delay), clustered pins (priority /
   category) and camp-block hulls (request count / response vs target).
   Colours come from the Kidana kit tokens (--kd-*), validated in
   web/palette_test.go: categorical gold/green/ink, priority brick/sky,
   diverging sky↔brick, sequential gold tints. */
(function () {
  "use strict";

  const STYLES = {
    day: "https://basemaps.cartocdn.com/gl/positron-gl-style/style.json",
    night: "https://basemaps.cartocdn.com/gl/dark-matter-gl-style/style.json",
  };
  const EMPTY = { type: "FeatureCollection", features: [] };
  // OpenStreetMap places (camps "مخيم 27 - 204", civil defence, clinics…).
  // The Carto basemap drops these, so they come from OpenFreeMap's
  // OpenMapTiles vector tiles and are styled with the kit colours.
  const OSM_PLACES = "https://tiles.openfreemap.org/planet";
  const PLACE_LAYERS = ["osm-camps", "osm-places"];

  let map = null;
  let popup = null;
  let ready = false;
  let tickets = EMPTY;
  let blocks = EMPTY;
  let tMeta = {};
  let bMeta = {};
  let selectedId = null;
  let hoverBlock = null;
  let pendingFly = null;
  let reqSeq = 0;

  const KD = () => window.KD;
  const t = (k) => KD().t(k);
  const c = (n) => KD().color(n);
  const fmt1 = (v) => Number(v).toFixed(v >= 100 ? 0 : 1);
  const st = () => (window.Alpine && Alpine.store("map")) || {
    night: false,
    layers: { heat: false, pins: true, blocks: true },
    heatWeight: "count",
    pinColor: "priority",
    blockMetric: "density",
  };
  const rtl = () => KD().cfg.dir === "rtl";
  const esc = (s) =>
    String(s == null ? "" : s).replace(/[&<>"']/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[ch]);
  const num = (v, d = 1) => (v == null ? "—" : Number(v).toFixed(v >= 100 ? 0 : d));
  // span: minutes → "45 min" / "5.9 h" / "4.8 days" (matches the KPI tiles).
  const span = (m) => {
    if (m == null) return "—";
    if (m < 120) return num(m) + " " + t("min");
    if (m < 2880) return (m / 60).toFixed(1) + " " + t("hr");
    return (m / 1440).toFixed(1) + " " + t("day");
  };

  // ---------------------------------------------------------------- init
  function init() {
    const el = document.getElementById("map");
    if (!el) return;
    if (!window.maplibregl) {
      el.innerHTML = '<p class="p-6 text-sm text-ink-80">The map library did not load. Check the network connection and reload.</p>';
      return;
    }
    try {
      if (maplibregl.getRTLTextPluginStatus && maplibregl.getRTLTextPluginStatus() === "unavailable") {
        maplibregl.setRTLTextPlugin("/static/vendor/mapbox-gl-rtl-text.min.js", true);
      }
    } catch (_) {
      /* labels still render, just without Arabic shaping */
    }
    const v = KD().cfg.siteViews[KD().cfg.site || ""] || KD().cfg.siteViews[""];
    if (maplibregl.supported && !maplibregl.supported({ failIfMajorPerformanceCaveat: false })) {
      noMap(el);
      return;
    }
    try {
      map = createMap(el, v);
    } catch (err) {
      map = null;
      noMap(el);
      console.error("map init failed", err);
      return;
    }
    const corner = rtl() ? "bottom-left" : "bottom-right";
    map.addControl(new maplibregl.NavigationControl({ showCompass: false }), corner);
    map.addControl(new ResetControl(), corner);
    map.on("style.load", onStyle);
    map.on("click", onClick);
    map.on("mousemove", onMove);
    map.on("mouseout", clearHover);
    window.addEventListener("resize", () => map && map.resize());
  }

  function noMap(el) {
    const ar = KD().cfg.lang === "ar";
    el.innerHTML =
      '<div class="flex h-full items-center justify-center p-8 text-center"><div class="grid gap-1 max-w-sm">' +
      '<p class="font-semibold">' + (ar ? "تعذّر عرض الخريطة على هذا الجهاز" : "The map can't be shown on this device") + "</p>" +
      '<p class="text-sm text-ink-80">' + (ar
        ? "لا يدعم المتصفح WebGL، أو أنه معطَّل. فعِّل تسريع الرسوميات في إعدادات المتصفح، ثم أعد تحميل الصفحة. وبقية اللوحة تعمل كالمعتاد."
        : "This browser has WebGL turned off or unsupported. Turn on graphics acceleration in the browser settings, then reload. The rest of the dashboard works normally.") +
      "</p></div></div>";
    document.querySelectorAll(".map-panel").forEach((p) => (p.hidden = true));
  }

  function createMap(el, v) {
    return new maplibregl.Map({
      container: el,
      style: st().night ? STYLES.night : STYLES.day,
      center: [v.Lon, v.Lat],
      zoom: v.Zoom,
      minZoom: 10,
      maxZoom: 19,
      maxBounds: [
        [39.7, 21.22],
        [40.15, 21.52],
      ],
      attributionControl: { compact: true },
      locale: KD().cfg.lang === "ar" ? { "NavigationControl.ZoomIn": "تكبير", "NavigationControl.ZoomOut": "تصغير", "NavigationControl.ResetBearing": "إعادة الاتجاه" } : undefined,
    });
  }

  class ResetControl {
    onAdd() {
      const div = document.createElement("div");
      div.className = "maplibregl-ctrl maplibregl-ctrl-group";
      const b = document.createElement("button");
      b.type = "button";
      b.title = KD().cfg.lang === "ar" ? "إعادة عرض الموقع" : "Reset view";
      b.setAttribute("aria-label", b.title);
      b.innerHTML =
        '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" style="margin:auto"><circle cx="12" cy="12" r="9"/><path d="M22 12h-4M6 12H2M12 6V2M12 22v-4"/></svg>';
      b.addEventListener("click", () => flyToSite(KD().filterValue("site")));
      div.appendChild(b);
      return div;
    }
    onRemove() {}
  }

  function labelFont() {
    const layers = map.getStyle().layers || [];
    for (const l of layers) {
      const f = l.layout && l.layout["text-font"];
      if (l.type === "symbol" && Array.isArray(f) && typeof f[0] === "string") return f;
    }
    return ["Open Sans Regular"];
  }

  function firstLabelLayer() {
    const layers = map.getStyle().layers || [];
    const l = layers.find((x) => x.type === "symbol");
    return l ? l.id : undefined;
  }

  // ---------------------------------------------------------------- layers
  function onStyle() {
    const before = firstLabelLayer();
    map.addSource("blocks", { type: "geojson", data: blocks, promoteId: undefined });
    map.addSource("heat", { type: "geojson", data: tickets });
    map.addSource("tickets", {
      type: "geojson",
      data: tickets,
      cluster: true,
      clusterMaxZoom: 16,
      clusterRadius: 44,
      clusterProperties: { p1: ["+", ["case", ["==", ["get", "p"], 1], 1, 0]] },
    });

    map.addLayer({ id: "blocks-fill", type: "fill", source: "blocks", paint: { "fill-opacity": 0.6 } }, before);
    map.addLayer(
      {
        id: "blocks-line",
        type: "line",
        source: "blocks",
        paint: {
          "line-color": ["case", ["boolean", ["feature-state", "hover"], false], c("ink"), c("gold-80")],
          "line-width": ["case", ["boolean", ["feature-state", "hover"], false], 2.25, 0.75],
        },
      },
      before
    );
    map.addLayer({ id: "heat", type: "heatmap", source: "heat", maxzoom: 18, paint: {} }, before);
    addPlaces();

    // Clusters: white chip with a ring coloured by P1 share (gold → brick).
    map.addLayer({
      id: "clusters-halo",
      type: "circle",
      source: "tickets",
      filter: ["has", "point_count"],
      paint: {
        "circle-color": p1ShareColor(),
        "circle-opacity": 0.18,
        "circle-radius": ["step", ["get", "point_count"], 20, 25, 25, 100, 31, 400, 38],
      },
    });
    map.addLayer({
      id: "clusters",
      type: "circle",
      source: "tickets",
      filter: ["has", "point_count"],
      paint: {
        "circle-color": "#ffffff",
        "circle-stroke-color": p1ShareColor(),
        "circle-stroke-width": 3,
        "circle-radius": ["step", ["get", "point_count"], 14, 25, 18, 100, 23, 400, 28],
      },
    });
    map.addLayer({
      id: "cluster-count",
      type: "symbol",
      source: "tickets",
      filter: ["has", "point_count"],
      layout: {
        "text-field": ["get", "point_count_abbreviated"],
        "text-font": labelFont(),
        "text-size": 11.5,
        "text-allow-overlap": true,
      },
      paint: { "text-color": c("ink") },
    });
    // Corrected locations (internal/geo/locate.go): a thin ring around the
    // pin, and for the selected ticket a dashed line back to the reported
    // point, so a moved position never looks like a reported one.
    map.addSource("geo-link", { type: "geojson", data: EMPTY });
    map.addLayer({
      id: "geo-link-line",
      type: "line",
      source: "geo-link",
      filter: ["==", ["geometry-type"], "LineString"],
      paint: { "line-color": c("ink"), "line-width": 1.5, "line-dasharray": [2, 2] },
    });
    map.addLayer({
      id: "geo-link-origin",
      type: "circle",
      source: "geo-link",
      filter: ["==", ["geometry-type"], "Point"],
      paint: { "circle-radius": 4.5, "circle-color": "rgba(0,0,0,0)", "circle-stroke-color": c("ink"), "circle-stroke-width": 1.5 },
    });
    map.addLayer({
      id: "points-moved",
      type: "circle",
      source: "tickets",
      filter: ["all", ["!", ["has", "point_count"]], ["match", ["coalesce", ["get", "g"], ""], ["moved", "placed"], true, false]],
      paint: {
        "circle-radius": ["interpolate", ["linear"], ["zoom"], 12, 6.5, 16, 10.5],
        "circle-color": "rgba(0,0,0,0)",
        "circle-stroke-width": 1.25,
      },
    });
    map.addLayer({ id: "points", type: "circle", source: "tickets", filter: ["!", ["has", "point_count"]], paint: {} });
    map.addLayer({
      id: "points-selected",
      type: "circle",
      source: "tickets",
      filter: ["==", ["get", "id"], -1],
      paint: {
        "circle-radius": 13,
        "circle-color": "rgba(0,0,0,0)",
        "circle-stroke-color": st().night ? "#ffffff" : c("ink"),
        "circle-stroke-width": 2.5,
      },
    });
    ready = true;
    apply();
    select(selectedId);
    if (pendingFly) {
      const f = pendingFly;
      pendingFly = null;
      flyTo(f.lon, f.lat, f.id);
    }
  }

  // ------------------------------------------------------- OSM places
  // Round map icons drawn once per style: kit-coloured disc, white ring,
  // white glyph (24-unit paths). 2× pixel ratio keeps them crisp.
  const GLYPHS = {
    camp: "M12 4.5 21 19h-6.2L12 14.2 9.2 19H3z",
    health: "M10 5h4v5h5v4h-5v5h-4v-5H5v-4h5z",
    fire: "M12 3c1 3 5 5 5 10a5 5 0 0 1-10 0c0-2 1-3.5 2-4.5 0 1.5.8 2.5 2 3-1-3 0-6 1-8.5z",
    police: "M12 3l7 3v5c0 4.5-3 8-7 10-4-2-7-5.5-7-10V6z",
    mosque: "M14.5 4a8 8 0 1 0 5.5 13.2A6.6 6.6 0 1 1 14.5 4z",
    wc: "",
  };
  function placeIcon(glyph, fill) {
    const px = 2, size = 22 * px;
    const cv = document.createElement("canvas");
    cv.width = cv.height = size;
    const g = cv.getContext("2d");
    g.beginPath();
    g.arc(size / 2, size / 2, size / 2 - 1.5 * px, 0, Math.PI * 2);
    g.fillStyle = fill;
    g.fill();
    g.lineWidth = 1.5 * px;
    g.strokeStyle = "#ffffff";
    g.stroke();
    g.fillStyle = "#ffffff";
    if (glyph === "wc") {
      g.font = "700 " + 8.5 * px + "px sans-serif";
      g.textAlign = "center";
      g.textBaseline = "middle";
      g.fillText("WC", size / 2, size / 2 + 0.5 * px);
    } else {
      const s = (size * 0.62) / 24;
      g.translate(size / 2 - 12 * s, size / 2 - 12 * s);
      g.scale(s, s);
      g.fill(new Path2D(GLYPHS[glyph]));
    }
    return { width: size, height: size, data: new Uint8Array(g.getImageData(0, 0, size, size).data.buffer) };
  }

  function addPlaces() {
    const fills = { camp: "#3F6E85", health: c("fail"), fire: "#B7742F", police: c("ink"), mosque: c("green"), wc: "#5E8FA3" };
    for (const k of Object.keys(GLYPHS)) {
      const id = "kd-" + k;
      if (!map.hasImage(id)) map.addImage(id, placeIcon(k, fills[k]), { pixelRatio: 2 });
    }
    map.addSource("osm", {
      type: "vector",
      url: OSM_PLACES,
      attribution: '<a href="https://openfreemap.org" target="_blank" rel="noopener">OpenFreeMap</a> © <a href="https://www.openmaptiles.org/" target="_blank" rel="noopener">OpenMapTiles</a>',
    });
    const lang = KD().cfg.lang === "ar" ? "ar" : "en";
    const name = ["coalesce", ["get", "name:" + lang], ["get", "name"]];
    const night = st().night;
    const text = (min) => ({
      "text-field": ["step", ["zoom"], "", min, name],
      "text-font": labelFont(),
      "text-size": ["interpolate", ["linear"], ["zoom"], min, 10, 18.5, 12.5],
      "text-offset": [0, 1.05],
      "text-anchor": "top",
      "text-max-width": 8,
      "text-optional": true,
      "icon-padding": 1,
    });
    const paint = {
      "text-color": night ? "#E6EEF2" : "#2F566A",
      "text-halo-color": night ? "rgba(20,22,24,0.9)" : "rgba(255,255,255,0.95)",
      "text-halo-width": 1.4,
    };
    // Camps: tents from z14.5 (dense, so collision thins them), names from z16.
    map.addLayer({
      id: "osm-camps",
      type: "symbol",
      source: "osm",
      "source-layer": "poi",
      minzoom: 14.5,
      filter: ["==", ["get", "class"], "campsite"],
      layout: Object.assign(text(16), {
        "icon-image": "kd-camp",
        "icon-size": ["interpolate", ["linear"], ["zoom"], 14.5, 0.55, 17, 0.9, 19, 1],
      }),
      paint,
    });
    // Services that matter on the ground; drawn above camps, names from z16.5.
    map.addLayer({
      id: "osm-places",
      type: "symbol",
      source: "osm",
      "source-layer": "poi",
      minzoom: 14,
      filter: ["match", ["get", "class"], ["hospital", "doctors", "fire_station", "police", "place_of_worship", "toilets"], true, false],
      layout: Object.assign(text(16.5), {
        "icon-image": [
          "match", ["get", "class"],
          ["hospital", "doctors"], "kd-health",
          "fire_station", "kd-fire",
          "police", "kd-police",
          "place_of_worship", "kd-mosque",
          "kd-wc",
        ],
        "icon-size": ["interpolate", ["linear"], ["zoom"], 14, 0.6, 17, 0.95],
        "symbol-sort-key": ["match", ["get", "class"], "toilets", 2, 1],
      }),
      paint,
    });
    // Toilets only once zoomed in — they are everywhere.
    map.setFilter("osm-places", [
      "all",
      ["match", ["get", "class"], ["hospital", "doctors", "fire_station", "police", "place_of_worship", "toilets"], true, false],
      ["any", ["!=", ["get", "class"], "toilets"], [">=", ["zoom"], 16]],
    ]);
  }

  function p1ShareColor() {
    return [
      "interpolate",
      ["linear"],
      ["/", ["get", "p1"], ["get", "point_count"]],
      0,
      c("gold-80"),
      0.15,
      c("gold"),
      0.4,
      c("fail"),
    ];
  }

  function quantileStops(values, max) {
    const v = values.filter((x) => x != null).sort((a, b) => a - b);
    if (!v.length) return [1, 2];
    const q = (p) => v[Math.min(v.length - 1, Math.floor(p * v.length))];
    const raw = [v[0], q(0.25), q(0.5), q(0.75), q(0.95), Math.max(max || 0, v[v.length - 1])];
    const out = [];
    raw.forEach((x) => {
      if (!out.length || x > out[out.length - 1]) out.push(x);
    });
    while (out.length < 2) out.push(out[out.length - 1] + 1);
    return out;
  }

  const RAMP = () => [c("gold-10"), c("gold-20"), c("gold-50"), c("gold-80"), c("gold"), c("gold")];

  function densityExpr() {
    const stops = quantileStops(
      blocks.features.map((f) => f.properties.ticket_count),
      bMeta.maxCount
    );
    const ramp = RAMP();
    const expr = ["interpolate", ["linear"], ["get", "ticket_count"]];
    stops.forEach((s, i) => expr.push(s, ramp[Math.round((i * (ramp.length - 2)) / Math.max(1, stops.length - 1))]));
    return { expr, stops };
  }

  // Diverging around the season target: sky = faster, ink-10 = on target,
  // brick = slower. The slow end stretches to the 90th percentile of block
  // averages (at least 3× target) so "bad" and "very bad" stay distinguishable.
  function responseExpr() {
    const target = bMeta.responseTargetMin || 6.75;
    const deltas = ((blocks && blocks.features) || [])
      .map((f) => f.properties.resp_delta_min)
      .filter((d) => d != null && d > 0)
      .sort((a, b) => a - b);
    const p90 = deltas.length ? deltas[Math.floor(0.9 * (deltas.length - 1))] : 0;
    const hi = Math.max(target * 3, p90);
    return {
      expr: [
        "case",
        ["!", ["has", "resp_delta_min"]],
        c("ink-5"),
        ["interpolate", ["linear"], ["get", "resp_delta_min"], -target, c("sky"), 0, c("ink-10"), hi * 0.35, c("fail-20"), hi, c("fail")],
      ],
      target,
      hi: target + hi,
    };
  }

  function heatWeight() {
    const p95 = tMeta.p95ResolutionMin || 60;
    switch (st().heatWeight) {
      case "p1":
        return ["case", ["==", ["get", "p"], 1], 1, 0];
      case "delay":
        return ["min", 1, ["/", ["coalesce", ["get", "rv"], 0], p95]];
      default:
        return 1;
    }
  }

  function pointColor() {
    if (st().pinColor === "category") {
      return ["match", ["get", "cat"], 0, c("gold"), 1, c("green"), 2, c("ink"), "#ffffff"];
    }
    return ["case", ["==", ["get", "p"], 1], c("fail"), c("sky")];
  }

  function apply() {
    if (!map || !ready) {
      legend();
      return;
    }
    const s = st();
    const vis = (on) => (on ? "visible" : "none");
    map.setLayoutProperty("heat", "visibility", vis(s.layers.heat));
    ["clusters-halo", "clusters", "cluster-count", "points", "points-selected", "points-moved", "geo-link-line", "geo-link-origin"].forEach((id) =>
      map.setLayoutProperty(id, "visibility", vis(s.layers.pins))
    );
    ["blocks-fill", "blocks-line"].forEach((id) => map.setLayoutProperty(id, "visibility", vis(s.layers.blocks)));
    PLACE_LAYERS.forEach((id) => map.getLayer(id) && map.setLayoutProperty(id, "visibility", vis(s.layers.places !== false)));

    // Heatmap: gold tints → brick at the hottest density (semantic heat).
    map.setPaintProperty("heat", "heatmap-weight", heatWeight());
    map.setPaintProperty("heat", "heatmap-color", [
      "interpolate",
      ["linear"],
      ["heatmap-density"],
      0,
      "rgba(181,150,102,0)",
      0.12,
      c("gold-20"),
      0.3,
      c("gold-50"),
      0.55,
      c("gold-80"),
      0.78,
      c("gold"),
      1,
      c("fail"),
    ]);
    map.setPaintProperty("heat", "heatmap-radius", ["interpolate", ["linear"], ["zoom"], 11, 10, 14, 22, 17, 40]);
    // Scale intensity to the total weight on the map so 7,700 stacked pins
    // don't saturate into one blob while a filtered handful stays visible.
    const feats = (tickets && tickets.features) || [];
    const p95 = tMeta.p95ResolutionMin || 60;
    const total =
      s.heatWeight === "p1"
        ? feats.filter((f) => f.properties.p === 1).length
        : s.heatWeight === "delay"
          ? feats.reduce((a, f) => a + Math.min(1, (f.properties.rv || 0) / p95), 0)
          : feats.length;
    const k = Math.sqrt(Math.min(1, 400 / Math.max(total, 1)));
    map.setPaintProperty("heat", "heatmap-intensity", ["interpolate", ["linear"], ["zoom"], 11, 0.7 * k, 15, 1.6 * k, 18, 2.4 * k]);
    map.setPaintProperty("heat", "heatmap-opacity", s.night ? 0.9 : 0.8);

    // Pins: priority uses size as a second channel (P1 larger); "Other"
    // categories are hollow rings (shape, not a 4th hue).
    const isCat = s.pinColor === "category";
    map.setPaintProperty("points", "circle-color", pointColor());
    map.setPaintProperty("points", "circle-radius", [
      "interpolate",
      ["linear"],
      ["zoom"],
      12,
      ["case", ["==", ["get", "p"], 1], 4.5, 3.5],
      16,
      ["case", ["==", ["get", "p"], 1], 8, 6],
    ]);
    map.setPaintProperty("points", "circle-stroke-color", isCat ? ["case", ["==", ["get", "cat"], 3], c("ink-60"), "#ffffff"] : "#ffffff");
    map.setPaintProperty("points", "circle-stroke-width", isCat ? ["case", ["==", ["get", "cat"], 3], 2, 1.5] : 1.5);

    // Blocks
    if (s.blockMetric === "response") {
      map.setPaintProperty("blocks-fill", "fill-color", responseExpr().expr);
    } else {
      map.setPaintProperty("blocks-fill", "fill-color", densityExpr().expr);
    }
    // Strong at overview zooms (a choropleth), receding at street level so
    // pins and street names stay legible through overlapping blocks.
    const op = s.night ? [0.55, 0.28] : [0.68, 0.34];
    // Street level (z17+): a faint tint only, so camp names, pins and the
    // basemap stay readable under the block outlines.
    map.setPaintProperty("blocks-fill", "fill-opacity", ["interpolate", ["linear"], ["zoom"], 12.5, op[0], 16, op[1], 17.5, op[1] * 0.4]);
    map.setPaintProperty("points-selected", "circle-stroke-color", s.night ? "#ffffff" : c("ink"));
    const linkColor = s.night ? "#ffffff" : c("ink");
    map.setPaintProperty("points-moved", "circle-stroke-color", linkColor);
    map.setPaintProperty("geo-link-line", "line-color", linkColor);
    map.setPaintProperty("geo-link-origin", "circle-stroke-color", linkColor);
    legend();
  }

  // ---------------------------------------------------------------- legend
  function ramp(colors) {
    return "background:linear-gradient(" + (rtl() ? "to left" : "to right") + "," + colors.join(",") + ")";
  }

  function legend() {
    const el = document.getElementById("map-legend");
    if (!el) return;
    const s = st();
    const parts = [];
    if (s.layers.pins) {
      let items;
      if (s.pinColor === "category") {
        const cats = KD().cfg.categories || [];
        const cols = [c("gold"), c("green"), c("ink")];
        items = cats
          .map((cat, i) => '<li class="flex items-center gap-2"><i class="legend-swatch" style="background:' + cols[i] + '"></i><span class="truncate">' + esc(cat.label) + "</span></li>")
          .join("");
        items +=
          '<li class="flex items-center gap-2"><i class="legend-swatch" style="background:#fff;border-color:' + c("ink-60") + '"></i>' + esc(t("lg.other")) + "</li>";
      } else {
        items =
          '<li class="flex items-center gap-2"><i class="legend-swatch h-3.5 w-3.5" style="background:' + c("fail") + '"></i>' + esc(t("p1.short")) +
          '</li><li class="flex items-center gap-2"><i class="legend-swatch h-2.5 w-2.5" style="background:' + c("sky") + '"></i>' + esc(t("p3.short")) + "</li>";
      }
      items +=
        '<li class="flex items-center gap-2"><i class="inline-block h-3.5 w-3.5 shrink-0 rounded-full bg-white" style="box-shadow:0 0 0 3px ' + c("gold") + ' inset"></i><span>' + esc(t("lg.cluster")) + "</span></li>";
      if ((tickets.features || []).some((f) => f.properties.g === "moved" || f.properties.g === "placed")) {
        items +=
          '<li class="flex items-center gap-2"><i class="inline-block h-3.5 w-3.5 shrink-0 rounded-full" style="box-shadow:0 0 0 1.25px ' + c("ink") + ' inset"></i><span>' + esc(t("lg.moved")) + "</span></li>";
      }
      parts.push('<div><p class="font-medium text-ink-80 mb-1.5">' + esc(t("map.pins")) + '</p><ul class="grid gap-1">' + items + "</ul></div>");
    }
    if (s.layers.heat) {
      const w = { count: "map.heat.count", p1: "map.heat.p1", delay: "map.heat.delay" }[s.heatWeight];
      parts.push(
        '<div><p class="font-medium text-ink-80 mb-1.5">' + esc(t("map.heat")) + ' <span class="text-ink-60">· ' + esc(t(w)) + '</span></p><div class="legend-ramp" style="' +
          ramp([c("gold-20"), c("gold-50"), c("gold-80"), c("gold"), c("fail")]) +
          '"></div><div class="mt-1 flex justify-between text-ink-60"><span>' + esc(t("lg.low")) + "</span><span>" + esc(t("lg.high")) + "</span></div></div>"
      );
    }
    if (s.layers.blocks) {
      if (s.blockMetric === "response") {
        const rx = responseExpr();
        parts.push(
          '<div><p class="font-medium text-ink-80 mb-1.5">' + esc(t("map.blocks.response")) + '</p><div class="legend-ramp" style="' +
            ramp([c("sky"), c("ink-10"), c("fail-20"), c("fail")]) +
            '"></div><div class="mt-1 grid grid-cols-3 text-ink-60"><span>' + esc(t("lg.faster")) + '</span><span class="text-center">' + esc(t("lg.target")) +
            ' <span class="num">' + esc(span(rx.target)) + '</span></span><span class="text-end">' + esc(t("lg.slower")) +
            ' <span class="num">≥ ' + esc(span(rx.hi)) + "</span></span></div></div>"
        );
      } else {
        const { stops } = densityExpr();
        parts.push(
          '<div><p class="font-medium text-ink-80 mb-1.5">' + esc(t("map.blocks.density")) + '</p><div class="legend-ramp" style="' +
            ramp(RAMP().slice(0, 5)) +
            '"></div><div class="mt-1 flex justify-between text-ink-60"><span class="num">' + stops[0] + '</span><span class="num">' + stops[stops.length - 1] + "</span></div></div>"
        );
      }
    }
    el.innerHTML = parts.join("");
    el.hidden = parts.length === 0;
  }

  // ---------------------------------------------------------------- interaction
  function hitLayers(ids) {
    return ids.filter((id) => map.getLayer(id) && map.getLayoutProperty(id, "visibility") !== "none");
  }

  function pickAt(point) {
    const pad = 8; // ≥24px hit target around small marks
    const box = [
      [point.x - pad, point.y - pad],
      [point.x + pad, point.y + pad],
    ];
    const pins = map.queryRenderedFeatures(box, { layers: hitLayers(["points", "clusters"]) });
    if (pins.length) {
      const pt = pins.find((f) => f.layer.id === "points");
      return pt || pins[0];
    }
    const bl = map.queryRenderedFeatures(point, { layers: hitLayers(["blocks-fill"]) });
    return bl[0] || null;
  }

  async function onClick(e) {
    const f = pickAt(e.point);
    if (!f) return;
    if (f.layer.id === "clusters") {
      const src = map.getSource("tickets");
      try {
        const z = await src.getClusterExpansionZoom(f.properties.cluster_id);
        map.easeTo({ center: f.geometry.coordinates, zoom: z + 0.2, duration: KD().reducedMotion() ? 0 : 500 });
      } catch (_) {
        map.easeTo({ center: f.geometry.coordinates, zoom: map.getZoom() + 2 });
      }
      return;
    }
    if (f.layer.id === "points") {
      KD().openTicket(f.properties.id);
      return;
    }
    if (f.layer.id === "blocks-fill") {
      KD().openBlock(f.properties.site, f.properties.block);
    }
  }

  function setHoverBlock(id) {
    if (hoverBlock !== null) map.setFeatureState({ source: "blocks", id: hoverBlock }, { hover: false });
    hoverBlock = id;
    if (id !== null) map.setFeatureState({ source: "blocks", id }, { hover: true });
  }

  function clearHover() {
    if (!map) return;
    map.getCanvas().style.cursor = "";
    if (popup) popup.remove();
    if (ready) setHoverBlock(null);
  }

  function onMove(e) {
    if (!ready) return;
    const f = pickAt(e.point);
    map.getCanvas().style.cursor = f ? "pointer" : "";
    if (!f) {
      clearHover();
      return;
    }
    let html = "";
    const p = f.properties;
    if (f.layer.id === "points") {
      setHoverBlock(null);
      html =
        '<p class="font-semibold"><span class="num">#' + p.id + "</span> · " + esc(p.p === 1 ? t("p1.short") : t("p3.short")) + "</p>" +
        '<p class="text-ink-80">' + esc(t("table.response")) + ' <span class="num">' + esc(span(p.rs)) + "</span>" +
        " · " + esc(t("table.resolution")) + ' <span class="num">' + esc(span(p.rv)) + "</span></p>" +
        geoLine(p) +
        '<p class="text-ink-60">' + esc(t("tt.open")) + "</p>";
    } else if (f.layer.id === "clusters") {
      setHoverBlock(null);
      const share = p.point_count ? (100 * p.p1) / p.point_count : 0;
      html =
        '<p class="font-semibold"><span class="num">' + p.point_count + "</span> " + esc(t("block.requests")) + "</p>" +
        '<p class="text-ink-80">' + esc(t("lg.p1share")) + ' <span class="num">' + share.toFixed(1) + "%</span></p>";
    } else {
      setHoverBlock(f.id);
      html =
        '<p class="font-semibold">' + esc(p.block) + "</p>" +
        '<p class="text-ink-80">' + (KD().showDigit(+p.ticket_count) ? '<span class="num">' + p.ticket_count + "</span> " : "") + esc(KD().noun(+p.ticket_count, "n.request")) +
        " · " + esc(t("block.p1.of")) + ' <span class="num">' + p.p1_count + "</span></p>" +
        '<p class="text-ink-80">' + esc(t("kpi.response")) + ' <span class="num">' + esc(span(p.med_response_min)) + "</span>" +
        (p.resp_within_pct != null ? ' · <span class="num">' + fmt1(p.resp_within_pct) + "%</span> " + esc(t("ch.withinPct")) : "") + "</p>" +
        (p.top_issue_ar || p.top_issue_en
          ? '<p class="text-ink-60">' + esc(t("tt.top")) + ": " + esc(KD().cfg.lang === "ar" ? p.top_issue_ar || p.top_issue_en : p.top_issue_en || p.top_issue_ar) + "</p>"
          : "");
    }
    if (!popup) popup = new maplibregl.Popup({ closeButton: false, closeOnClick: false, offset: 14, maxWidth: "260px" });
    popup.setLngLat(e.lngLat).setHTML('<div dir="' + KD().cfg.dir + '">' + html + "</div>").addTo(map);
  }

  // ---------------------------------------------------------------- public API
  // geoLine: tooltip line for a pin whose position is not plainly confirmed.
  function geoLine(p) {
    if (!p.g) return "";
    const txt = p.g === "moved" ? t("geo.tt.moved").replace("%s", '<span class="num">' + esc(p.off) + "</span>") : esc(t("geo.prec")) + ": " + esc(t("geo.prec." + p.g));
    return '<p class="text-ink-80">' + txt + "</p>";
  }

  function select(id) {
    selectedId = id;
    if (!map || !ready || !map.getLayer("points-selected")) return;
    map.setFilter("points-selected", ["all", ["!", ["has", "point_count"]], ["==", ["get", "id"], id == null ? -1 : id]]);
    // Moved ticket: dashed line from where it was reported to where it is shown.
    const f = id == null ? null : (tickets.features || []).find((x) => x.properties.id === id);
    const rl = f && f.properties.rl;
    map.getSource("geo-link").setData(
      rl
        ? {
            type: "FeatureCollection",
            features: [
              { type: "Feature", geometry: { type: "LineString", coordinates: [rl, f.geometry.coordinates] }, properties: {} },
              { type: "Feature", geometry: { type: "Point", coordinates: rl }, properties: {} },
            ],
          }
        : EMPTY
    );
  }

  function flyTo(lon, lat, id) {
    if (!map) return;
    if (!ready) {
      pendingFly = { lon, lat, id };
      return;
    }
    select(id);
    map.flyTo({ center: [lon, lat], zoom: Math.max(map.getZoom(), 17), duration: KD().reducedMotion() ? 0 : 1200 });
  }

  function flyToSite(site) {
    if (!map) return;
    const v = KD().cfg.siteViews[site || ""] || KD().cfg.siteViews[""];
    map.flyTo({ center: [v.Lon, v.Lat], zoom: v.Zoom, duration: KD().reducedMotion() ? 0 : 1200, essential: false });
  }

  function setNight(on) {
    if (!map) return;
    ready = false;
    if (popup) popup.remove();
    hoverBlock = null;
    map.setStyle(on ? STYLES.night : STYLES.day, { diff: false });
  }

  async function refresh(query) {
    if (!map) return;
    const seq = ++reqSeq;
    const q = query ? "?" + query : "";
    try {
      const [tr, br] = await Promise.all([fetch("/api/tickets.geojson" + q), fetch("/api/blocks.geojson" + q)]);
      if (!tr.ok || !br.ok) throw new Error("HTTP " + tr.status + "/" + br.status);
      const [tj, bj] = await Promise.all([tr.json(), br.json()]);
      if (seq !== reqSeq) return; // a newer filter already landed
      tickets = tj;
      blocks = bj;
      tMeta = tj.meta || {};
      bMeta = bj.meta || {};
      if (tMeta.categories) KD().cfg.categories = tMeta.categories.map((x) => ({ ar: x.ar, en: x.en, label: KD().cfg.lang === "ar" ? x.ar || x.en : x.en || x.ar }));
      if (ready) {
        hoverBlock = null;
        map.getSource("tickets").setData(tickets);
        map.getSource("heat").setData(tickets);
        map.getSource("blocks").setData(blocks);
        select(selectedId);
      }
      apply();
    } catch (err) {
      console.error("map refresh failed", err);
    }
  }

  // map() exposes the MapLibre instance for debugging and browser tests.
  window.KDMap = { init, apply, refresh, select, flyTo, flyToSite, setNight, map: () => map };
})();
