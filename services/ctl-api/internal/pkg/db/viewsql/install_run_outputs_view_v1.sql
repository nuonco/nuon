/* each install deploy's and sandbox run's outputs as install state reads them: its runner jobs
   deep-merged with the newest job winning. Deploys skip create-apply-plan jobs. known is false
   when no job produced outputs, in which case outputs is an empty object. Soft-deleted rows stay
   so history walks can stop at them. */
SELECT
    o.owner_type,
    o.owner_id,
    o.org_id,
    o.install_id,
    o.resource_id,
    o.status,
    o.created_at,
    o.deleted_at,
    merged.known,
    merged.outputs
FROM (
    SELECT
        'install_deploys' AS owner_type,
        d.id AS owner_id,
        d.org_id,
        ic.install_id,
        d.install_component_id AS resource_id,
        d.status,
        d.created_at,
        d.deleted_at
    FROM
        install_deploys d
        JOIN install_components ic ON ic.id = d.install_component_id
    UNION ALL
    SELECT
        'install_sandbox_runs',
        r.id,
        r.org_id,
        r.install_id,
        r.install_sandbox_id,
        r.status,
        r.created_at,
        r.deleted_at
    FROM
        install_sandbox_runs r
) o
CROSS JOIN LATERAL (
    WITH RECURSIVE jobs AS (
        SELECT
            row_number() OVER (ORDER BY j.created_at, j.id) AS rank,
            j.outputs
        FROM
            runner_jobs_view_v3 j
        WHERE
            j.owner_id = o.owner_id
            AND j.owner_type = o.owner_type
            AND j.deleted_at = 0
            AND jsonb_typeof(j.outputs) = 'object'
            AND (o.owner_type = 'install_sandbox_runs' OR j.operation IS DISTINCT FROM 'create-apply-plan')
    ),
    nodes AS (
        SELECT jobs.rank, ARRAY[e.key] AS path, e.value, jsonb_typeof(e.value) = 'object' AS is_object
        FROM jobs, jsonb_each(jobs.outputs) e
        UNION ALL
        SELECT n.rank, n.path || e.key, e.value, jsonb_typeof(e.value) = 'object'
        FROM nodes n, jsonb_each(n.value) e
        WHERE n.is_object
    ),
    writes AS (
        SELECT path, max(rank) FILTER (WHERE NOT is_object) AS scalar_rank, max(rank) AS any_rank
        FROM nodes
        GROUP BY path
    ),
    /* a newer non-object write replaces everything older at and below its path; at the node's own
       path any newer write replaces a non-object, while two objects merge */
    survivors AS (
        SELECT n.*
        FROM nodes n
        WHERE NOT EXISTS (
            SELECT 1
            FROM generate_series(1, cardinality(n.path)) depth
            JOIN writes w ON w.path = n.path[1:depth]
            WHERE CASE
                WHEN depth < cardinality(n.path) OR n.is_object THEN w.scalar_rank
                ELSE w.any_rank
            END > n.rank
        )
    ),
    /* an object every surviving writer agrees is an object is rebuilt key by key; anything else
       is written whole by the one job that still owns it */
    shared AS (
        SELECT path FROM survivors WHERE is_object GROUP BY path HAVING count(*) > 1
    ),
    items AS (
        SELECT row_number() OVER (ORDER BY cardinality(path), path) AS i, path, value
        FROM (
            SELECT path, '{}'::jsonb AS value FROM shared
            UNION ALL
            SELECT s.path, s.value
            FROM survivors s
            WHERE NOT EXISTS (SELECT 1 FROM shared sh WHERE sh.path = s.path)
                AND (cardinality(s.path) = 1 OR EXISTS (
                    SELECT 1 FROM shared sh WHERE sh.path = s.path[1:cardinality(s.path) - 1]
                ))
        ) x
    ),
    folded AS (
        SELECT 0::bigint AS i, '{}'::jsonb AS acc
        UNION ALL
        SELECT items.i, jsonb_set(folded.acc, items.path, items.value)
        FROM folded JOIN items ON items.i = folded.i + 1
    )
    SELECT
        EXISTS (SELECT 1 FROM jobs) AS known,
        (SELECT acc FROM folded ORDER BY i DESC LIMIT 1) AS outputs
) merged
