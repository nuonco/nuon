SELECT
    h.install_id,
    h.revision::text || ':' || COALESCE(r.revision, 0)::text AS source_version
FROM install_state_heads h
JOIN installs i ON i.id = h.install_id AND i.deleted_at = 0
LEFT JOIN install_drift_refreshes r ON r.install_id = h.install_id
