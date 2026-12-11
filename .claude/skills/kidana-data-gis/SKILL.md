
name: kidana-data-gis
description: Domain rules, exact Excel schema, Arabic/English field mappings, duration parsing, and Mashaer GIS specifications for Kidana Development Company service request data. Always use when writing ingestion, database schemas, KPI calculations, or map visualizations.
---

# Kidana Mashaer Service Request & GIS Domain Specification

## 1. Source Workbook Structure (`2nd anal .xlsx`)
- **Primary Fact Sheet:** `List of Service Requests` (7,747 rows, 41 columns).
- **KPI Definitions Sheet:** `Defention ` (note trailing space in sheet name).
- **Phase Comparison Sheet:** `Sheet4` (`Readiness` vs `Season` benchmarks).
- **Overall KPI Matrix:** `ovar all KPI` (note spelling).
- **Customer Satisfaction Benchmarks:** `Sheet12` (Aggregate scores: `CSAT = 0.943` [94.3%], `CES = 0.944` [94.4%], `Speed = 0.930` [93.0%]).

## 2. Critical Data Sanitization Rules
1. **Non-Breaking Spaces (`\u00a0` / `\xa0`):** Almost every Arabic text cell and several column headers contain Unicode non-breaking spaces (`\u00a0`) and trailing spaces.
   - Normalize ALL header names and cell string values using:
     `strings.TrimSpace(strings.ReplaceAll(s, "\u00a0", " "))` and collapse multiple spaces into single spaces.
   - Exact raw header quirks to handle after trimming:
     - `'جهة المعالجة '` -> trims to `'جهة المعالجة'`
     - `'Treat'` values `'Kidana Assets '` and `'External Party '` -> trim to `'Kidana Assets'` and `'External Party'`
     - `'Response Esclation'` (intentional spelling in Excel) -> map to `response_escalation`
2. **Duration String Parsing (`زمن الاستجابه` & `Resolution Time`):**
   - Values are formatted inconsistently in case and components, e.g.:
     - `"0 Days 0 Hours 0 Minutes 18 Seconds"`
     - `"0 days 0 hours 19 minutes"` (seconds omitted)
     - `"26 days 5 hours 15 minutes"`
     - Empty / `NaN` (common when `تاريخ المباشره` is null).
   - Parse with case-insensitive regex `(?i)(?:(\d+)\s*days?)?\s*(?:(\d+)\s*hours?)?\s*(?:(\d+)\s*minutes?)?\s*(?:(\d+)\s*seconds?)?` into `sql.NullInt64` total seconds.
3. **Timestamps:**
   - `تاريخ فتح البلاغ` -> `opened_at` (ISO-8601 UTC/Asia-Riyadh string `2006-01-02 15:04:05`)
   - `تاريخ المباشره` -> `dispatched_at` (nullable)
   - `تاريخ المعالجة` -> `resolved_at` (nullable)
   - `Status Date` -> `status_date`
   - Also compute `lifespan_seconds = resolved_at - opened_at` when both timestamps exist.

## 3. Exact Column-to-Schema Mapping (`List of Service Requests`)
| Excel Column (Normalized) | SQLite Column | Type / Notes |
| :--- | :--- | :--- |
| `Service Request` | `sr_id` | `INTEGER PRIMARY KEY` |
| `Site` | `site` | `TEXT` (`MINA`, `ARAFAT`, `MUZDALFA`) |
| `Source` | `source` | `TEXT` (`WhatsApp`, `Call`, `RASD`, `CAD`, `Chat-Bots`, `Tetra`, `Scada`, `Mobile`, `Malik`, `Letter`) |
| `Status` / `Status Description` | `status` / `status_desc` | `TEXT` |
| `Class1` / `Class1 English` | `class1_ar` / `class1_en` | `TEXT` (Top-level asset/service category) |
| `Class2` / `Class2 English` | `class2_ar` / `class2_en` | `TEXT` (Sub-system / asset type) |
| `Class3` / `Class3 English` | `class3_ar` / `class3_en` | `TEXT` (Component) |
| `Class4` / `Class4 English` | `class4_ar` / `class4_en` | `TEXT` (Failure mode / issue) |
| `Work Zone` | `work_zone` | `TEXT` |
| `LOCATION` | `location_code` | `TEXT` (Signpost/شاخص e.g. `3/518` or asset tag e.g. `309034`) |
| `المربع` | `block_name` | `TEXT` (Camp Block e.g. `مربع 34`, `مربع 8-6`) |
| `المنطقة` | `zone_name` | `TEXT` (Zone e.g. `منطقة أ`, `منطقة ب`, `منطقة ج`) |
| `Asset` | `asset_id` | `TEXT` |
| `REQUESTOR NO.` | `requestor_phone` | `TEXT` (Join key for external CSAT survey CSV/XLSX imports) |
| `Contract` / `Contractor` | `contract_code` / `contractor` | `TEXT` |
| `REPORTED NAME` / `Reported By` | `reported_name` / `reported_by` | `TEXT` |
| `زمن الاستجابه` | `response_seconds` | `INTEGER NULL` |
| `Response Esclation` | `response_escalation` | `TEXT NULL` (e.g. `التصعيد الاول للاستجابة`) |
| `Resolution Time` | `resolution_seconds` | `INTEGER NULL` |
| `Resolution Escalation` | `resolution_escalation` | `TEXT NULL` |
| `الجهة` | `reporting_entity` | `TEXT` (e.g. `الدفاع المدني`, `هيئة الهلال الأحمر السعودي`) |
| `Details` | `details_ar` | `TEXT` (Field notes with شاخص details) |
| `Latitude(Y)` | `lat` | `REAL NOT NULL` |
| `Longitude(X)` | `lon` | `REAL NOT NULL` |
| `Internal Priority` | `priority` | `INTEGER DEFAULT 3` (`1` = Critical/Emergency, `3` = Normal) |
| `Ticket in Other Party` | `external_ticket_id` | `TEXT NULL` |
| `جهة المعالجة` | `handling_party_ar` | `TEXT` (`أصول كدانة` vs `جهات خارجية`) |
| `Treat` | `treat` | `TEXT` (`Kidana Assets` vs `External Party`) |

## 4. Operational Phases & KPI Formulas (from `Defention ` & `Sheet4`)
- **Preparation Period:** Before 15 Dhul-Qi'dah 1447H (before May 2, 2026).
- **Readiness Period (فترة الجاهزية):** 15 Dhul-Qi'dah – 6 Dhul-Hijjah 1447H (`2026-05-02` to `2026-05-22`). Benchmark: ~3,614 SRs, Kidana avg response `8.64 min`, avg resolve `91.41 min`.
- **Operation / Season Period (فترة التشغيل):** 7 – 13 Dhul-Hijjah 1447H (`2026-05-23` to `2026-05-30`). Benchmark: ~2,078 SRs, Kidana avg response `3.62 min`, avg resolve `42.48 min`.
- **Derived `period` column:** Automatically tag each row during ingestion as `Preparation`, `Readiness`, or `Operation` based on `opened_at` date ranges above.
- **KPI Definitions:**
  - **Average Response Time (mins):** `AVG(response_seconds) / 60.0` (time from SR receipt until accepted and field response begins).
  - **Average Resolution Time (mins):** `AVG(resolution_seconds) / 60.0` (time from assignment until corrective action completed).
  - **Average Lifespan (mins):** `AVG(lifespan_seconds) / 60.0` (time from `opened_at` to `resolved_at`).
  - **Escalation Rate (%):** Percentage of tickets where `response_escalation != ''` OR `resolution_escalation != ''`.
  - **CSAT / CES / Speed:** Support per-ticket ratings if a survey file is uploaded (`csat_score`, `ces_score`, `speed_score` on 1–5 scale, Top-Two-Box `>= 4` percentage); otherwise display the verified `Sheet12` benchmark (`CSAT: 94.3%`, `CES: 94.4%`, `Speed: 93.0%`) clearly badged as `Season Benchmark`.

## 5. Mashaer Geospatial Map Rules (MapLibre GL JS)
- **Site Bounding Centers:**
  - **All Mashaer:** `[39.9250, 21.3850]`, zoom `11.8`
  - **Mina (`MINA`):** `[39.8920, 21.4135]`, zoom `14.2`
  - **Muzdalifah (`MUZDALFA`):** `[39.9260, 21.3920]`, zoom `13.8`
  - **Arafat (`ARAFAT`):** `[39.9750, 21.3480]`, zoom `13.8`
- **Block (`المربع`) Polygon Generation:** Because the Excel provides point coordinates (`lat`, `lon`) and `المربع` labels without external shapefiles, compute a buffered **Convex Hull** (with a small ~25m minimum radius buffer for 1–2 point blocks) per `(site, block_name)` in Go and serve at `GET /api/blocks.geojson` with aggregated properties (`ticket_count`, `p1_count`, `avg_response_min`, `avg_resolution_min`, `escalation_pct`, `top_issue_ar`, `top_issue_en`, `csat_pct`).