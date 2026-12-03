/* for each changed component output, the deploy that introduced the producer's current value:
   the oldest deploy in the unbroken run of active or inactive deploys, ending at the producer's
   current deploy, whose merged outputs hold that value. The walk stops at a soft-deleted deploy
   or one with no recorded outputs, leaving the deploy unknown. Read for detail pages only; the
   drift summary never joins it. */
SELECT
    d.org_id,
    d.install_id,
    d.resource_id,
    c.key AS name,
    src.id AS source_deploy_id
FROM install_output_drifts_view_v1 d
CROSS JOIN LATERAL jsonb_each(d.changed_outputs) c
JOIN install_deploys d0 ON d0.id = c.value ->> 'source_deploy_id'
CROSS JOIN LATERAL (
    SELECT string_to_array(substr(c.key, strpos(c.key, '.outputs.') + 9), '.') AS path,
        c.value -> 'new' AS value,
        COALESCE((c.value ->> 'new_present')::boolean, false) AS present
) cur
/* the newest deploy, at or before the current one, that breaks the run */
LEFT JOIN LATERAL (
    SELECT h.owner_id, h.created_at, h.deleted_at <> 0 OR NOT h.known AS opaque
    FROM install_run_outputs_view_v1 h
    WHERE h.owner_type = 'install_deploys'
        AND h.resource_id = d0.install_component_id
        AND h.status IN ('active', 'inactive')
        AND (h.created_at, h.owner_id) <= (d0.created_at, d0.id)
        AND (h.deleted_at <> 0 OR NOT h.known
            OR ((h.outputs #> cur.path) IS NOT NULL) IS DISTINCT FROM cur.present
            OR (cur.present AND (h.outputs #> cur.path) IS DISTINCT FROM cur.value))
    ORDER BY h.created_at DESC, h.owner_id DESC
    LIMIT 1
) boundary ON true
/* the oldest deploy after it, or the first deploy when the value never differed */
LEFT JOIN LATERAL (
    SELECT x.id
    FROM install_deploys x
    WHERE NOT COALESCE(boundary.opaque, false)
        AND x.install_component_id = d0.install_component_id
        AND x.status IN ('active', 'inactive')
        AND (x.created_at, x.id) <= (d0.created_at, d0.id)
        AND (boundary.owner_id IS NULL OR (x.created_at, x.id) > (boundary.created_at, boundary.owner_id))
    ORDER BY x.created_at, x.id
    LIMIT 1
) src ON true
