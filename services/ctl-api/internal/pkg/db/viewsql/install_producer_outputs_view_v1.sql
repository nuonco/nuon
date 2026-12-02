/* each producer's outputs as install state reads them: the component's state deploy and the
   install's state sandbox run deep-merge their runner jobs with the newest job winning, and the
   install stack decodes its outputs hstore */
SELECT
    p.resource_type,
    p.org_id,
    p.install_id,
    p.resource_id,
    p.producer_path,
    p.source_id,
    merged.outputs
FROM (
    SELECT
        'component' AS resource_type,
        ic.org_id,
        ic.install_id,
        ic.id AS resource_id,
        'components.' || c.name AS producer_path,
        d.id AS source_id,
        'install_deploys' AS owner_type
    FROM
        install_components ic
        JOIN components c ON c.id = ic.component_id AND c.deleted_at = 0
        CROSS JOIN LATERAL (
            SELECT sd.id, sd.deleted_at
            FROM install_deploys sd
            WHERE sd.install_component_id = ic.id
                AND sd.status IN ('active', 'inactive')
            ORDER BY sd.created_at DESC
            LIMIT 1
        ) d
    WHERE
        ic.deleted_at = 0
        AND d.deleted_at = 0
    UNION ALL
    SELECT
        'sandbox',
        r.org_id,
        r.install_id,
        r.install_sandbox_id,
        'sandbox',
        r.id,
        'install_sandbox_runs'
    FROM
        install_sandbox_runs_state_view_v1 r
    WHERE
        r.deleted_at = 0
) p
CROSS JOIN LATERAL (
    WITH RECURSIVE jobs AS (
        SELECT
            row_number() OVER (ORDER BY j.created_at, j.id) AS rank,
            j.outputs
        FROM
            runner_jobs_view_v3 j
        WHERE
            j.owner_id = p.source_id
            AND j.owner_type = p.owner_type
            AND j.deleted_at = 0
            AND jsonb_typeof(j.outputs) = 'object'
            AND (p.owner_type = 'install_sandbox_runs' OR j.operation IS DISTINCT FROM 'create-apply-plan')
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
    SELECT acc AS outputs FROM folded ORDER BY i DESC LIMIT 1
) merged
UNION ALL
SELECT
    'stack',
    s.org_id,
    s.install_id,
    s.id,
    'install_stack',
    o.install_stack_version_run_id,
    COALESCE((
        SELECT jsonb_object_agg(e.key, CASE
            WHEN e.value IS NULL THEN 'null'::jsonb
            WHEN e.value LIKE '{%' THEN e.value::jsonb
            WHEN e.value LIKE 'map[%]' THEN COALESCE((
                SELECT jsonb_object_agg(split_part(f.pair, ':', 1), to_jsonb(substr(f.pair, strpos(f.pair, ':') + 1)) ORDER BY f.n)
                FROM regexp_split_to_table(substr(e.value, 5, length(e.value) - 5), '\s+') WITH ORDINALITY f(pair, n)
                WHERE strpos(f.pair, ':') > 0
            ), '{}'::jsonb)
            ELSE to_jsonb(e.value)
        END)
        FROM each(o.data) e
    ), '{}'::jsonb)
FROM
    install_stacks s
    LEFT JOIN install_stack_outputs o ON o.install_stack_id = s.id AND o.deleted_at = 0
WHERE
    s.deleted_at = 0
    AND EXISTS (SELECT 1 FROM install_stack_versions v WHERE v.install_stack_id = s.id AND v.deleted_at = 0)
