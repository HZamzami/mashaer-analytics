/* Kidana Mashaer dashboard — ECharts panels.
   Dataviz rules applied: thin marks, hairline ink-10 grid, no dual axes
   (two measures → two panels), colour follows the entity, every chart has a
   table twin, text uses text inks (never the series colour). */
(function () {
  "use strict";

  const charts = {};
  let data = null;
  let reqSeq = 0;
  let suppressBrush = false;

  const KD = () => window.KD;
  const t = (k) => KD().t(k);
  const c = (n) => KD().color(n);
  const rtl = () => KD().cfg.dir === "rtl";
  const lang = () => KD().cfg.lang;
  const font = () => getComputedStyle(document.documentElement).getPropertyValue("--kd-font").trim() || "sans-serif";
  const esc = (s) =>
    String(s == null ? "" : s).replace(/[&<>"']/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[ch]);
  const fmt = (v, d = 1) => (v == null ? "—" : Number(v).toFixed(v >= 100 ? 0 : d));
  const int = (n) => Number(n || 0).toLocaleString("en-US");
  const countHTML = (n, key) => (KD().showDigit(n) ? '<span class="num">' + int(n) + "</span> " : "") + esc(KD().noun(n, key));
  const dmy = (iso) => iso.slice(8, 10) + "/" + iso.slice(5, 7);
  const trim = (s, n) => (s && s.length > n ? s.slice(0, n - 1) + "…" : s || "");
  // span: minutes as a readable number + unit (min < 2 h ≤ hours < 2 days ≤ days).
  const span = (m) => {
    if (m == null) return "—";
    if (m < 120) return fmt(m) + " " + t("min");
    if (m < 2880) return (m / 60).toFixed(1) + " " + t("hr");
    return (m / 1440).toFixed(1) + " " + t("day");
  };
  // spanScale: axis interval/max in minutes that land on round hours or days.
  const nice = (x) => {
    const p = Math.pow(10, Math.floor(Math.log10(x)));
    const f = x / p;
    return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 2.5 ? 2.5 : f <= 5 ? 5 : 10) * p;
  };
  const spanScale = (max, ticks = 4) => {
    if (!(max > 0)) return {};
    const unit = max < 120 ? 1 : max < 2880 ? 60 : 1440;
    const step = nice(max / unit / ticks) * unit;
    return { interval: step, max: Math.ceil(max / step) * step, min: 0 };
  };
  // One unit per axis, picked from the axis maximum (same thresholds as
  // spanScale) and named once in the axis title. Bar labels carry their own
  // unit instead ("4.7 min" next to "2.2 h"): a bare "0.08" hours is unreadable.
  const unitFor = (max) => (max < 120 ? { div: 1, key: "min" } : max < 2880 ? { div: 60, key: "hr" } : { div: 1440, key: "day" });
  const tickIn = (u) => (v) => String(+(v / u.div).toFixed(1));

  // Category labels: wrapped by measured width (ECharts' own truncation cuts
  // mid-word and can leave two long names looking identical). Each line is
  // wrapped in a first-strong isolate (FSI…PDI) so it takes its direction from
  // its own text, not the page: ECharts draws SVG text in an LTR context, and
  // contractor names are Arabic even in the English UI, so without it brackets
  // and the ellipsis land on the wrong side. Not RLM: Firefox gives SVG text
  // that starts with RLM no box, and the label disappears.
  const FSI = "\u2068";
  const PDI = "\u2069";
  let measureCtx = null;
  const textWidth = (s, size) => {
    measureCtx = measureCtx || document.createElement("canvas").getContext("2d");
    measureCtx.font = size + "px " + font();
    return measureCtx.measureText(s).width;
  };
  function wrap(s, px, maxLines, size) {
    const words = String(s || "").trim().split(/\s+/);
    const lines = [];
    let cur = "";
    for (const w of words) {
      const next = cur ? cur + " " + w : w;
      if (!cur || textWidth(next, size) <= px) {
        cur = next;
        continue;
      }
      lines.push(cur);
      cur = w;
      if (lines.length === maxLines) break;
    }
    const cut = lines.length === maxLines;
    if (!cut) lines.push(cur);
    let last = lines[lines.length - 1];
    if (cut || textWidth(last, size) > px) {
      while (last.length > 1 && textWidth(last + "…", size) > px) last = last.slice(0, -1);
      last = last.trimEnd() + "…";
    }
    lines[lines.length - 1] = last;
    return lines.map((l) => FSI + l + PDI).join("\n");
  }
  // labelWidth: room for category names, a share of the chart's width.
  const labelWidth = (ch, share, cap) => Math.max(110, Math.min(cap, ch.getWidth() * share));
  const axisName = (u) => t("ax." + u.key);
  let contractorMetric = "response";

  function base() {
    return {
      animation: !KD().reducedMotion(),
      animationDuration: 300,
      textStyle: { fontFamily: font(), color: c("ink-80"), fontSize: 12 },
      tooltip: {
        confine: true,
        backgroundColor: "#ffffff",
        borderColor: c("ink-10"),
        borderWidth: 1,
        padding: [8, 10],
        textStyle: { color: c("ink"), fontFamily: font(), fontSize: 12 },
        extraCssText: "box-shadow:0 10px 15px -3px rgb(76 79 83 / .12);border-radius:10px;direction:" + KD().cfg.dir,
      },
    };
  }

  const axisLine = () => ({ lineStyle: { color: c("ink-30") } });
  const split = () => ({ lineStyle: { color: c("ink-10"), type: "solid" } });

  function get(id) {
    const el = document.getElementById("chart-" + id);
    if (!el || !window.echarts) return null;
    if (!charts[id]) {
      charts[id] = echarts.init(el, null, { renderer: "svg" });
      new ResizeObserver(() => charts[id] && charts[id].resize()).observe(el);
    }
    return charts[id];
  }

  function init() {
    if (!window.echarts) {
      document.querySelectorAll('[id^="chart-"]').forEach((el) => {
        el.innerHTML = '<p class="p-4 text-sm text-ink-80">The chart library did not load. Check the network connection and reload.</p>';
      });
      return;
    }
    window.addEventListener("resize", resize);
  }

  function resize() {
    Object.values(charts).forEach((ch) => ch.resize());
  }

  async function refresh(query) {
    if (!window.echarts) return;
    const seq = ++reqSeq;
    try {
      const r = await fetch("/api/charts" + (query ? "?" + query : ""));
      if (!r.ok) throw new Error("HTTP " + r.status);
      const d = await r.json();
      if (document.fonts && document.fonts.ready) await document.fonts.ready;
      if (seq !== reqSeq) return;
      data = d;
      timeline();
      pareto();
      contractor();
      phases();
    } catch (err) {
      console.error("charts refresh failed", err);
    }
  }

  // ---------------------------------------------------------------- timeline (signature)
  function days(from, to) {
    const out = [];
    const d = new Date(from + "T00:00:00Z");
    const end = new Date(to + "T00:00:00Z");
    while (d <= end) {
      out.push(d.toISOString().slice(0, 10));
      d.setUTCDate(d.getUTCDate() + 1);
    }
    return out;
  }

  function prevDay(iso) {
    const d = new Date(iso + "T00:00:00Z");
    d.setUTCDate(d.getUTCDate() - 1);
    return d.toISOString().slice(0, 10);
  }

  function timeline() {
    const ch = get("timeline");
    if (!ch) return;
    // Phones: short phase/Arafah labels so they do not collide.
    const narrow = ch.getWidth() < 560;
    const pb = data.phaseBounds;
    const daily = data.daily || [];
    if (!daily.length) {
      ch.clear();
      return;
    }
    const first = daily[0].date < "2026-03-01" ? daily[0].date : "2026-03-01";
    const last = daily[daily.length - 1].date > pb.operationEnd ? daily[daily.length - 1].date : pb.operationEnd;
    const dates = days(first, last);
    const byDate = Object.fromEntries(daily.map((p) => [p.date, p]));

    // Highlight the active window: explicit dates, else the selected phase.
    let from = KD().filterValue("from");
    let to = KD().filterValue("to");
    const period = KD().filterValue("period");
    if (!from && !to && period) {
      if (period === "Preparation") [from, to] = [first, prevDay(pb.readinessStart)];
      if (period === "Readiness") [from, to] = [pb.readinessStart, prevDay(pb.operationStart)];
      if (period === "Operation") [from, to] = [pb.operationStart, pb.operationEnd];
    }
    const active = from || to;
    const inRange = (d) => (!from || d >= from) && (!to || d <= to);

    const bars = dates.map((d) => ({
      value: byDate[d] ? byDate[d].count : 0,
      p1: byDate[d] ? byDate[d].p1 : 0,
      itemStyle: { color: active ? (inRange(d) ? c("gold") : c("ink-10")) : c("gold-80"), borderRadius: [2, 2, 0, 0] },
    }));

    const opt = Object.assign(base(), {
      grid: { left: 8, right: 8, top: 26, bottom: 4, containLabel: true },
      xAxis: {
        type: "category",
        data: dates,
        inverse: rtl(),
        axisTick: { show: false },
        axisLine: axisLine(),
        axisLabel: { color: c("ink-60"), fontSize: 10, formatter: dmy, hideOverlap: true },
      },
      yAxis: {
        type: "value",
        position: rtl() ? "right" : "left",
        splitNumber: 2,
        splitLine: split(),
        axisLabel: { color: c("ink-60"), fontSize: 10 },
      },
      tooltip: Object.assign(base().tooltip, {
        trigger: "axis",
        axisPointer: { type: "shadow", shadowStyle: { color: "rgba(76,79,83,0.06)" } },
        formatter: (ps) => {
          const p = ps[0];
          const b = bars[p.dataIndex];
          const d = dates[p.dataIndex];
          return (
            '<b class="num">' + d.slice(8, 10) + "/" + d.slice(5, 7) + "/" + d.slice(0, 4) + "</b><br>" +
            esc(t("ch.count")) + ': <b class="num">' + int(b.value) + "</b><br>" +
            esc(t("ch.p1")) + ': <span class="num">' + int(b.p1) + "</span>"
          );
        },
      }),
      brush: {
        xAxisIndex: 0,
        brushType: "lineX",
        brushMode: "single",
        transformable: false,
        brushStyle: { color: "rgba(181,150,102,0.10)", borderColor: c("gold"), borderWidth: 1 },
        outOfBrush: { colorAlpha: 1 },
        throttleType: "debounce",
        throttleDelay: 250,
      },
      toolbox: { show: false },
      series: [
        {
          type: "bar",
          name: t("ch.count"),
          data: bars,
          barCategoryGap: "18%",
          markArea: {
            silent: true,
            label: { show: !narrow, color: c("ink-80"), fontSize: 11, position: "insideTop", distance: 2 },
            data: [
              [
                { name: narrow ? t("period.Readiness") : t("period.Readiness") + " · " + t("ch.readiness.start"), xAxis: pb.readinessStart, itemStyle: { color: c("green-10") } },
                { xAxis: prevDay(pb.operationStart) },
              ],
              [
                {
                  name: t("period.Operation"),
                  xAxis: pb.operationStart,
                  itemStyle: { color: c("gold-10") },
                  label: { position: rtl() ? "insideTopLeft" : "insideTopRight", distance: 4 },
                },
                { xAxis: pb.operationEnd },
              ],
            ],
          },
          markLine: {
            silent: true,
            symbol: "none",
            // Anchored so the text runs back into the chart from the line (the
            // Arafah line sits near the edge and a centred label got clipped).
            label: { formatter: narrow ? t("ch.arafah") : t("ch.arafah") + " · " + t("ch.arafah.hijri"), color: c("ink"), fontSize: 11, position: "end", align: rtl() ? "left" : "right" },
            lineStyle: { color: c("ink-60"), width: 1, type: "solid" },
            data: [{ xAxis: pb.arafah }],
          },
        },
      ],
    });
    ch.setOption(opt, true);

    // Drag-to-select: the brush is always armed.
    ch.dispatchAction({ type: "takeGlobalCursor", key: "brush", brushOption: { brushType: "lineX", brushMode: "single" } });
    suppressBrush = true;
    const f = KD().filterValue("from");
    const tt = KD().filterValue("to");
    if (f || tt) {
      const i0 = Math.max(0, f ? dates.indexOf(f) : 0);
      const i1 = tt ? dates.indexOf(tt) : dates.length - 1;
      if (i0 >= 0 && i1 >= 0) ch.dispatchAction({ type: "brush", areas: [{ brushType: "lineX", xAxisIndex: 0, coordRange: [i0, i1] }] });
    } else {
      ch.dispatchAction({ type: "brush", areas: [] });
    }
    suppressBrush = false;

    ch.off("brushEnd");
    ch.on("brushEnd", (e) => {
      if (suppressBrush) return;
      const a = e.areas && e.areas[0];
      if (!a) {
        if (KD().filterValue("from") || KD().filterValue("to")) KD().setFilters({ from: "", to: "" });
        return;
      }
      let [i0, i1] = a.coordRange;
      i0 = Math.max(0, Math.min(dates.length - 1, Math.round(i0)));
      i1 = Math.max(0, Math.min(dates.length - 1, Math.round(i1)));
      if (i0 > i1) [i0, i1] = [i1, i0];
      KD().setFilters({ from: dates[i0], to: dates[i1], period: "" });
    });
  }

  // ---------------------------------------------------------------- Pareto
  // Ranked bars; the "vital few" up to the 80% cut are gold, the rest muted.
  // The folded tail ("Other") is stated in the subtitle, not drawn — one huge
  // bar would flatten the ranking.
  function pareto() {
    const ch = get("pareto");
    const rows = data.pareto || [];
    const bars = rows.filter((r) => r.key);
    const other = rows.find((r) => !r.key);
    const vital = bars.filter((r) => r.vital);
    const sub = document.getElementById("sub-pareto");
    if (sub && vital.length) {
      sub.innerHTML =
        countHTML(vital.length, "n.system.has") + ' <span class="num">' + fmt(vital[vital.length - 1].cumPct) + "%</span> " + esc(t("ch.vital.sub")) +
        (other ? ' <span class="text-ink-60">· ' + esc(t("ch.other.sub")).replace("%s", '<span class="num">' + int(other.count) + "</span>") + "</span>" : "");
    }
    table("pareto", [t("ch.category"), t("ch.count"), t("ch.cum")], rows.map((r) => [r.label, int(r.count), fmt(r.cumPct) + "%"]), "tnn");
    if (!ch) return;
    if (!bars.length) return ch.clear();
    const shown = bars.slice().reverse(); // largest on top
    const cutIdx = shown.findIndex((r) => r.vital); // lowest vital bar; the cut sits just below it
    const lw = labelWidth(ch, 0.26, 190);
    ch.setOption(
      Object.assign(base(), {
        grid: { left: 12, right: 12, top: 8, bottom: 4, containLabel: true },
        // axisLine off: with the hidden band axis present, ECharts would draw the
        // x axis "on zero" of it, straight through the bottom bar.
        xAxis: { type: "value", inverse: rtl(), splitLine: split(), axisLine: { show: false }, axisLabel: { color: c("ink-60"), fontSize: 10 } },
        yAxis: [
          {
            type: "category",
            data: shown.map((r) => r.label),
            position: rtl() ? "right" : "left",
            axisTick: { show: false },
            axisLine: { show: false },
            axisLabel: { color: c("ink"), fontSize: 11.5, interval: 0, align: rtl() ? "left" : "right", margin: 10, formatter: (v) => wrap(v, lw, 1, 11.5) },
          },
          // Hidden twin in band units: a category axis can't place a line
          // between two bars, this one can (band k is centred on k).
          { type: "value", show: false, min: -0.5, max: shown.length - 0.5 },
        ],
        tooltip: Object.assign(base().tooltip, {
          trigger: "item",
          formatter: (p) => {
            const r = shown[p.dataIndex];
            return "<b>" + esc(r.label) + "</b><br>" + esc(t("ch.count")) + ': <b class="num">' + int(r.count) + "</b><br>" + esc(t("ch.cum")) + ': <span class="num">' + fmt(r.cumPct) + "%</span>";
          },
        }),
        series: [
          {
            type: "bar",
            data: shown.map((r) => ({ value: r.count, itemStyle: { color: r.vital ? c("gold") : c("ink-30"), borderRadius: rtl() ? [4, 0, 0, 4] : [0, 4, 4, 0] } })),
            barMaxWidth: 14,
            label: { show: true, position: rtl() ? "left" : "right", color: c("ink-80"), fontSize: 11, formatter: (p) => int(p.value) },
            cursor: "pointer",
          },
          {
            type: "line",
            yAxisIndex: 1,
            data: [],
            silent: true,
            markLine:
              cutIdx > 0
                ? {
                    silent: true,
                    symbol: "none",
                    lineStyle: { color: c("ink-60"), type: [3, 3], width: 1 },
                    // "end" is the far end of the value axis on both sides; "start" sat on the names.
                    label: { formatter: "80%", color: c("ink-80"), fontSize: 10, position: "insideEndTop" },
                    data: [{ yAxis: cutIdx - 0.5 }],
                  }
                : undefined,
          },
        ],
      }),
      true
    );
    ch.off("click");
    ch.on("click", (p) => {
      if (p.seriesIndex !== 0) return;
      const r = shown[p.dataIndex];
      if (r && r.key) KD().setFilters({ c2: r.key });
    });
  }

  // ---------------------------------------------------------------- contractors
  // Share of each contractor's requests handled within the Kidana target
  // (0–100 %, one measure at a time via the card-head switch). Times are
  // right-skewed — a few requests stay open for days — so a mean in hours
  // says little; "% within target" plus the median does. A bar under 50 %
  // means the median is over target (brick).
  function contractor() {
    const ch = get("contractor");
    const rows = data.contractor || [];
    const tg = data.targets || {};
    const pct = (v) => (v == null ? "—" : fmt(v) + "%");
    table(
      "contractor",
      [t("ch.contractor"), t("ch.count"), t("seg.response") + " · " + t("ch.median"), t("ch.withinPct"), t("seg.resolution") + " · " + t("ch.median"), t("ch.withinPct"), t("ch.esc")],
      rows.map((r) => [r.name, int(r.count), span(r.responseMin), pct(r.responseWithinPct), span(r.resolutionMin), pct(r.resolutionWithinPct), fmt(r.escalationPct) + "%"]),
      "tnqnqnn"
    );
    const res = contractorMetric === "resolution";
    const target = res ? tg.resolutionMin : tg.responseMin;
    const sub = document.getElementById("sub-contractor");
    if (sub && !sub.dataset.base) sub.dataset.base = sub.textContent;
    if (sub) {
      sub.innerHTML =
        esc(sub.dataset.base) + (target ? ' <span class="num">(≤ ' + esc(span(target)) + ")</span>" : "") +
        ' <span class="inline-flex items-center gap-1 ms-1"><i class="kpi-dot bg-gold"></i>' + esc(t("ch.under")) +
        '</span> <span class="inline-flex items-center gap-1 ms-1"><i class="kpi-dot bg-fail"></i>' + esc(t("ch.over")) + "</span>";
    }
    if (!ch) return;
    if (!rows.length) return ch.clear();
    const within = res ? "resolutionWithinPct" : "responseWithinPct";
    const med = res ? "resolutionMin" : "responseMin";
    const mean = res ? "resolutionAvgMin" : "responseAvgMin";
    const shown = rows.slice().reverse();
    const lw = labelWidth(ch, 0.3, 240);
    ch.setOption(
      Object.assign(base(), {
        // Room past 100 % for the "41% · 13 min" bar labels.
        grid: Object.assign({ top: 22, bottom: 26, containLabel: true }, rtl() ? { left: 92, right: 12 } : { left: 12, right: 92 }),
        xAxis: {
          type: "value",
          inverse: rtl(),
          min: 0,
          max: 100,
          interval: 25,
          splitLine: split(),
          name: t("ch.withinPct") + " %",
          nameLocation: "middle",
          nameGap: 24,
          nameTextStyle: { color: c("ink-60"), fontSize: 10.5 },
          axisLabel: { color: c("ink-60"), fontSize: 10, formatter: (v) => v + "%" },
        },
        yAxis: {
          type: "category",
          data: shown.map((r) => r.name),
          position: rtl() ? "right" : "left",
          axisTick: { show: false },
          axisLine: { show: false },
          axisLabel: { color: c("ink"), fontSize: 11, lineHeight: 13, interval: 0, align: rtl() ? "left" : "right", margin: 10, formatter: (v) => wrap(v, lw, 2, 11) },
        },
        tooltip: Object.assign(base().tooltip, {
          trigger: "item",
          formatter: (p) => {
            const r = shown[p.dataIndex];
            return (
              "<b>" + esc(r.name) + "</b><br>" + esc(t("ch.count")) + ': <span class="num">' + int(r.count) + "</span><br>" +
              esc(res ? t("seg.resolution") : t("seg.response")) + " — " + esc(t("ch.withinPct")) + ': <b class="num">' + pct(r[within]) + "</b><br>" +
              esc(t("ch.median")) + ': <b class="num">' + esc(span(r[med])) + "</b> · " +
              esc(t("ch.mean")) + ': <span class="num">' + esc(span(r[mean])) + "</span><br>" +
              esc(t("ch.esc")) + ': <span class="num">' + fmt(r.escalationPct) + "%</span>"
            );
          },
        }),
        series: [
          {
            type: "bar",
            barMaxWidth: 14,
            cursor: "pointer",
            showBackground: true,
            backgroundStyle: { color: c("ink-5"), borderRadius: 4 },
            data: shown.map((r) => ({
              value: r[within],
              itemStyle: { color: r[within] != null && r[within] < 50 ? c("fail") : c("gold"), borderRadius: rtl() ? [4, 0, 0, 4] : [0, 4, 4, 0] },
            })),
            label: {
              show: true,
              position: rtl() ? "left" : "right",
              color: c("ink-80"),
              fontSize: 10.5,
              // FSI…PDI keeps "41% · 13 min" in reading order inside SVG text.
              formatter: (p) => FSI + pct(p.value) + " · " + span(shown[p.dataIndex][med]) + PDI,
            },
            markLine: {
              silent: true,
              symbol: "none",
              lineStyle: { color: c("ink"), width: 1, type: [3, 3] },
              label: { formatter: t("ch.half"), color: c("ink-60"), fontSize: 10, position: "end" },
              data: [{ xAxis: 50 }],
            },
          },
        ],
      }),
      true
    );
    ch.off("click");
    ch.on("click", (p) => {
      const r = shown[p.dataIndex];
      if (r) KD().setFilters({ contractor: r.name });
    });
  }

  function setContractorMetric(m) {
    contractorMetric = m === "resolution" ? "resolution" : "response";
    document.querySelectorAll("[data-contractor-metric]").forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.contractorMetric === contractorMetric)));
    if (data) contractor();
  }
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-contractor-metric]");
    if (b) setContractorMetric(b.dataset.contractorMetric);
  });

  // ---------------------------------------------------------------- Readiness vs Season
  // Two panels (response | resolution), the response panel on the reading-start
  // side. Bars are this season's actuals coloured by phase; the ink tick on each
  // bar is the report's benchmark for the same party and phase.
  function phases() {
    const ch = get("phases");
    const rows = data.phases || [];
    const partyLabel = (p) => (p === "Kidana" ? t("kpi.kidana") : t("kpi.external"));
    table(
      "phases",
      [t("ch.party"), t("ch.phase"), t("ch.count"), t("ch.avgResp"), t("ch.bench"), t("ch.avgRes"), t("ch.bench")],
      rows.map((r) => [partyLabel(r.party), t("period." + r.period), int(r.count), span(r.responseMin), span(r.benchResponseMin), span(r.resolutionMin), span(r.benchResolutionMin)]),
      "ttnqqqq"
    );
    if (!ch) return;
    if (!rows.length) return ch.clear();
    const cats = rows.map((r) => partyLabel(r.party) + "\n" + t("period." + r.period));
    const phaseColor = (p) => (p === "Readiness" ? c("green") : c("gold"));
    // Panel 0 = response, on the reading-start side. Narrow cards (phones)
    // stack the panels so the four bar labels get the full width.
    const narrow = ch.getWidth() < 560;
    const start = (v) => (rtl() ? { right: v } : { left: v });
    const side = (i) => (narrow || i === 0 ? start("2%") : start("52%"));
    const grid = (i) =>
      narrow
        ? Object.assign({ top: i === 0 ? 44 : "56%", height: "30%", width: "94%", containLabel: true }, side(i))
        : Object.assign({ top: 48, bottom: 34, width: "45%", containLabel: true }, side(i));
    const maxOf = (a, b) => Math.max(...rows.map((r) => Math.max(r[a] || 0, r[b] || 0)));
    const maxResp = maxOf("responseMin", "benchResponseMin");
    const maxRes = maxOf("resolutionMin", "benchResolutionMin");
    const units = [unitFor(maxResp), unitFor(maxRes)];
    const bars = (key) => rows.map((r) => ({ value: r[key], itemStyle: { color: phaseColor(r.period), borderRadius: [4, 4, 0, 0] } }));
    const benchSeries = (i, key) => ({
      type: "scatter",
      name: t("ch.bench"),
      xAxisIndex: i,
      yAxisIndex: i,
      symbol: "rect",
      symbolSize: [30, 3],
      itemStyle: { color: c("ink") },
      z: 5,
      data: rows.map((r) => r[key]),
    });
    // Each panel title sits at the start edge of its own panel.
    const titleTop = (i) => (narrow && i === 1 ? "49%" : 4);
    ch.setOption(
      Object.assign(base(), {
        title: [
          Object.assign({ text: t("ch.avgResp"), textStyle: { fontSize: 12, fontWeight: 600, color: c("ink") }, top: titleTop(0) }, side(0)),
          Object.assign({ text: t("ch.avgRes"), textStyle: { fontSize: 12, fontWeight: 600, color: c("ink") }, top: titleTop(1) }, side(1)),
        ],
        legend: {
          bottom: 0,
          itemWidth: 14,
          itemHeight: 8,
          itemGap: 18,
          textStyle: { color: c("ink-80"), fontSize: 11 },
          data: [
            { name: t("period.Readiness"), icon: "roundRect", itemStyle: { color: c("green") } },
            { name: t("period.Operation"), icon: "roundRect", itemStyle: { color: c("gold") } },
            { name: t("ch.bench"), icon: "rect", itemStyle: { color: c("ink") } },
          ],
        },
        grid: [grid(0), grid(1)],
        xAxis: [0, 1].map((i) => ({
          gridIndex: i,
          type: "category",
          data: cats,
          inverse: rtl(),
          axisTick: { show: false },
          axisLine: axisLine(),
          axisLabel: { color: c("ink-80"), fontSize: 10.5, interval: 0, lineHeight: 14 },
        })),
        yAxis: [maxResp, maxRes].map((max, i) => ({
          gridIndex: i,
          type: "value",
          position: rtl() ? "right" : "left",
          splitLine: split(),
          name: axisName(units[i]),
          nameLocation: "end",
          nameGap: 10,
          nameTextStyle: { color: c("ink-60"), fontSize: 10.5, align: rtl() ? "right" : "left" },
          axisLabel: { color: c("ink-60"), fontSize: 10, formatter: tickIn(units[i]) },
          ...spanScale(max, 4),
        })),
        tooltip: Object.assign(base().tooltip, {
          trigger: "item",
          formatter: (p) => {
            const r = rows[p.dataIndex];
            const resp = p.seriesIndex <= 1;
            const actual = resp ? r.responseMin : r.resolutionMin;
            const b = resp ? r.benchResponseMin : r.benchResolutionMin;
            const med = resp ? r.responseMedianMin : r.resolutionMedianMin;
            return (
              "<b>" + esc(partyLabel(r.party)) + " · " + esc(t("period." + r.period)) + "</b><br>" +
              esc(resp ? t("ch.avgResp") : t("ch.avgRes")) + "<br>" +
              esc(t("ch.actual")) + ': <b class="num">' + esc(span(actual)) + "</b><br>" +
              esc(t("ch.median")) + ': <span class="num">' + esc(span(med)) + "</span><br>" +
              esc(t("ch.bench")) + ': <span class="num">' + esc(span(b)) + "</span><br>" +
              esc(t("ch.count")) + ': <span class="num">' + int(r.count) + "</span>"
            );
          },
        }),
        series: [
          {
            type: "bar", name: t("ch.actual"), xAxisIndex: 0, yAxisIndex: 0, barMaxWidth: 34, data: bars("responseMin"),
            label: { show: true, position: "top", color: c("ink-80"), fontSize: 10.5, formatter: (p) => span(p.value) },
          },
          benchSeries(0, "benchResponseMin"),
          {
            type: "bar", name: t("ch.actual"), xAxisIndex: 1, yAxisIndex: 1, barMaxWidth: 34, data: bars("resolutionMin"),
            label: { show: true, position: "top", color: c("ink-80"), fontSize: 10.5, formatter: (p) => span(p.value) },
          },
          benchSeries(1, "benchResolutionMin"),
          // Legend proxies (no data) so the phase colours are named. Scatter, not
          // bar: an empty bar series still reserves a slot and pushed the
          // response bars off their benchmark ticks.
          { type: "scatter", name: t("period.Readiness"), xAxisIndex: 0, yAxisIndex: 0, data: [], itemStyle: { color: c("green") } },
          { type: "scatter", name: t("period.Operation"), xAxisIndex: 0, yAxisIndex: 0, data: [], itemStyle: { color: c("gold") } },
        ],
      }),
      true
    );
  }

  // ---------------------------------------------------------------- table twins
  // kinds: one letter per column. t = text (start; <bdi> so a name in the other
  // language keeps the cell's alignment), n = number/percent (end; LTR span),
  // q = number with a unit word (end; page direction, so "4.7 د" reads right).
  // Start/end follow the page language: EN text left, numbers right; AR mirrored.
  // Never set dir or .num on the <td> itself: it would flip start/end.
  function table(id, head, rows, kinds) {
    const el = document.getElementById("table-" + id);
    if (!el) return;
    const k = (i) => kinds[i] || "n";
    const cell = (v, i) =>
      k(i) === "t"
        ? "<td><bdi>" + esc(v) + "</bdi></td>"
        : '<td class="text-end whitespace-nowrap"><span class="' + (k(i) === "q" ? "qty" : "num") + '">' + esc(v) + "</span></td>";
    el.innerHTML =
      '<table class="table text-xs"><thead><tr>' +
      head.map((h, i) => '<th scope="col"' + (k(i) === "t" ? "" : ' class="text-end"') + ">" + esc(h) + "</th>").join("") +
      "</tr></thead><tbody>" +
      rows.map((r) => "<tr>" + r.map(cell).join("") + "</tr>").join("") +
      "</tbody></table>";
  }

  window.KDCharts = { init, refresh, resize };
})();
