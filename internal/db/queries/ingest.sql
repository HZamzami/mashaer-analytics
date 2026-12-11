-- name: UpsertTicket :exec
INSERT INTO tickets (
  sr_id, site, source, status, status_desc, status_date,
  class1_ar, class1_en, class2_ar, class2_en, class3_ar, class3_en, class4_ar, class4_en,
  work_zone, location_code, block_name, zone_name, asset_id, requestor_phone,
  contract_code, contractor, reported_name, reported_by,
  response_seconds, response_escalation, resolution_seconds, resolution_escalation,
  reporting_entity, details_ar, lat, lon, geo_valid, priority, external_ticket_id,
  handling_party_ar, treat, opened_at, dispatched_at, resolved_at, lifespan_seconds, period, rep_lat, rep_lon, imported_at
) VALUES (
  @sr_id, @site, @source, @status, @status_desc, @status_date,
  @class1_ar, @class1_en, @class2_ar, @class2_en, @class3_ar, @class3_en, @class4_ar, @class4_en,
  @work_zone, @location_code, @block_name, @zone_name, @asset_id, @requestor_phone,
  @contract_code, @contractor, @reported_name, @reported_by,
  @response_seconds, @response_escalation, @resolution_seconds, @resolution_escalation,
  @reporting_entity, @details_ar, @lat, @lon, @geo_valid, @priority, @external_ticket_id,
  @handling_party_ar, @treat, @opened_at, @dispatched_at, @resolved_at, @lifespan_seconds, @period, @rep_lat, @rep_lon, datetime('now')
)
ON CONFLICT(sr_id) DO UPDATE SET
  search_norm=NULL, site=excluded.site, source=excluded.source, status=excluded.status, status_desc=excluded.status_desc,
  status_date=excluded.status_date, class1_ar=excluded.class1_ar, class1_en=excluded.class1_en,
  class2_ar=excluded.class2_ar, class2_en=excluded.class2_en, class3_ar=excluded.class3_ar,
  class3_en=excluded.class3_en, class4_ar=excluded.class4_ar, class4_en=excluded.class4_en,
  work_zone=excluded.work_zone, location_code=excluded.location_code, block_name=excluded.block_name,
  zone_name=excluded.zone_name, asset_id=excluded.asset_id, requestor_phone=excluded.requestor_phone,
  contract_code=excluded.contract_code, contractor=excluded.contractor, reported_name=excluded.reported_name,
  reported_by=excluded.reported_by, response_seconds=excluded.response_seconds,
  response_escalation=excluded.response_escalation, resolution_seconds=excluded.resolution_seconds,
  resolution_escalation=excluded.resolution_escalation, reporting_entity=excluded.reporting_entity,
  details_ar=excluded.details_ar, lat=excluded.lat, lon=excluded.lon, geo_valid=excluded.geo_valid,
  priority=excluded.priority, external_ticket_id=excluded.external_ticket_id,
  handling_party_ar=excluded.handling_party_ar, treat=excluded.treat, opened_at=excluded.opened_at,
  dispatched_at=excluded.dispatched_at, resolved_at=excluded.resolved_at,
  lifespan_seconds=excluded.lifespan_seconds, period=excluded.period, imported_at=excluded.imported_at,
  rep_lat=excluded.rep_lat, rep_lon=excluded.rep_lon, geo_precision='', geo_offset_m=NULL;

-- name: UpsertBenchmark :exec
INSERT INTO benchmarks(key, period, party, value) VALUES (?, ?, ?, ?)
ON CONFLICT(key, period, party) DO UPDATE SET value = excluded.value;

-- name: UpsertMeta :exec
INSERT INTO meta(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value;

-- name: TicketExists :one
SELECT sr_id FROM tickets WHERE sr_id = ?;

-- name: LatestTicketByPhone :one
SELECT sr_id FROM tickets WHERE requestor_phone = ? ORDER BY opened_at DESC LIMIT 1;

-- name: LatestTicketByPhoneBefore :one
SELECT sr_id FROM tickets WHERE requestor_phone = ? AND opened_at <= ? ORDER BY opened_at DESC LIMIT 1;

-- name: InsertSurveyResponse :exec
INSERT INTO survey_responses
  (sr_id, requestor_phone, csat_score, ces_score, speed_score, survey_at, matched_sr_id, match_method, source_file)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ApplySurvey :exec
UPDATE tickets SET
  csat_score = COALESCE(@csat, csat_score), ces_score = COALESCE(@ces, ces_score),
  speed_score = COALESCE(@speed, speed_score), survey_at = COALESCE(@survey_at, survey_at, datetime('now'))
WHERE sr_id = @sr_id;

-- name: ListReportedPositions :many
SELECT sr_id, site, location_code, rep_lat, rep_lon FROM tickets;

-- name: DeleteLocations :exec
DELETE FROM locations;

-- name: InsertLocation :exec
INSERT INTO locations(site, location_code, lat, lon, reports, support, spread_m, kind)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: SetTicketPosition :exec
UPDATE tickets SET lat = ?, lon = ?, geo_valid = ?, geo_precision = ?, geo_offset_m = ? WHERE sr_id = ?;

-- name: ListSearchPending :many
SELECT sr_id, block_name, zone_name, contractor,
       class1_ar, class1_en, class2_ar, class2_en, class3_ar, class3_en, class4_ar, class4_en,
       source, details_ar
FROM tickets WHERE search_norm IS NULL;

-- name: SetSearchNorm :exec
UPDATE tickets SET search_norm = ? WHERE sr_id = ?;
