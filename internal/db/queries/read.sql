-- name: CountTickets :one
SELECT COUNT(*) FROM tickets;

-- name: ListMeta :many
SELECT key, value FROM meta;

-- name: ListBenchmarks :many
SELECT key, period, party, value FROM benchmarks;

-- name: GetTicket :one
SELECT t.*,
       CAST(COALESCE(l.reports, 0) AS INTEGER) AS loc_reports,
       CAST(COALESCE(l.support, 0) AS INTEGER) AS loc_support
FROM tickets t
LEFT JOIN locations l ON l.site = t.site AND l.location_code = t.location_code
WHERE t.sr_id = ?;

-- name: BlockSite :one
SELECT site FROM tickets WHERE block_name = ? GROUP BY site ORDER BY COUNT(*) DESC LIMIT 1;

-- CategorySlots: the three most frequent Class1 categories in the whole dataset.
-- name: CategorySlots :many
SELECT class1_en, CAST(MAX(class1_ar) AS TEXT) AS class1_ar, COUNT(*) AS n FROM tickets
WHERE class1_en <> '' GROUP BY class1_en ORDER BY COUNT(*) DESC, class1_en LIMIT 3;
