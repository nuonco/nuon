/* each applied component deploy and sandbox run compares the outputs its last finished job
   consumed (preferring the apply) against its producers' current outputs; without a recorded
   snapshot the state is unknown */
SELECT
    o.resource_type,
    i.org_id,
    i.id AS install_id,
    o.resource_id,
    CASE
        WHEN snap.values IS NULL THEN 'unknown'
        WHEN changes.items IS NOT NULL THEN 'changed'
        /* entries recorded with only a digest kept no value to compare */
        WHEN EXISTS (
            SELECT 1 FROM jsonb_each(snap.values) e
            WHERE COALESCE(e.value ->> 'value_digest', '') <> ''
        ) THEN 'unknown'
        ELSE 'in-sync'
    END AS outputs_state,
    changes.items AS changed_outputs
FROM installs i
/* merge every producer's jobs once per install; filtering the merge view by install_id is the
   only predicate that reaches inside it */
CROSS JOIN LATERAL (
    SELECT COALESCE(jsonb_object_agg(p.producer_path, jsonb_build_object(
        'outputs', p.outputs,
        'resource_type', p.resource_type,
        'resource_id', p.resource_id,
        'source_id', p.source_id
    )), '{}'::jsonb) AS by_path
    FROM install_producer_outputs_view_v1 p
    WHERE p.install_id = i.id AND p.org_id = i.org_id
) producers
CROSS JOIN LATERAL (
    SELECT 'install_component' AS resource_type, live.install_component_id AS resource_id,
        live.id AS owner_id
    FROM install_deploys_live_view_v1 live
    WHERE live.install_id = i.id AND live.org_id = i.org_id
    UNION ALL
    SELECT 'install_sandbox', live.install_sandbox_id, live.id
    FROM install_sandbox_runs_live_view_v1 live
    WHERE live.install_id = i.id AND live.org_id = i.org_id
) o
LEFT JOIN LATERAL (
    /* an apply's values count only when they match the latest finished plan before it; otherwise
       the applied plan may have consumed different values, so the evidence is unknown */
    SELECT CASE
        WHEN jsonb_typeof(s.values) IS DISTINCT FROM 'object' THEN NULL
        WHEN j.operation <> 'apply-plan' THEN s.values
        WHEN s.values = (
            SELECT ps.values
            FROM install_output_snapshots ps
            JOIN runner_jobs pj ON pj.id = ps.runner_job_id
            WHERE ps.install_id = i.id
                AND ps.org_id = i.org_id
                AND ps.owner_id = o.owner_id
                AND pj.operation = 'create-apply-plan'
                AND pj.status = 'finished'
                AND (pj.created_at, pj.id) < (j.created_at, j.id)
            ORDER BY pj.created_at DESC, pj.id DESC
            LIMIT 1
        ) THEN s.values
    END AS values
    FROM install_output_snapshots s
    JOIN runner_jobs j ON j.id = s.runner_job_id
    WHERE s.install_id = i.id
        AND s.org_id = i.org_id
        AND s.owner_id = o.owner_id
        AND j.status = 'finished'
    ORDER BY j.operation = 'apply-plan' DESC, j.created_at DESC, j.id DESC
    LIMIT 1
) snap ON true
LEFT JOIN LATERAL (
    SELECT jsonb_object_agg(e.key, jsonb_build_object(
        'old', e.value -> 'value',
        'new', cur.value,
        'old_present', cur.old_present,
        'new_present', cur.value IS NOT NULL,
        'source_component_id', ic.component_id,
        'source_deploy_id', CASE WHEN p ->> 'resource_type' = 'component' THEN p ->> 'source_id' END
    )) AS items
    FROM jsonb_each(snap.values) e
    CROSS JOIN LATERAL (SELECT producers.by_path -> split_part(e.key, '.outputs.', 1) AS p) producer
    LEFT JOIN install_components ic ON p ->> 'resource_type' = 'component' AND ic.id = p ->> 'resource_id'
    CROSS JOIN LATERAL (
        SELECT (p -> 'outputs') #> string_to_array(substr(e.key, strpos(e.key, '.outputs.') + 9), '.') AS value,
            COALESCE((e.value ->> 'present')::boolean, false) AS old_present
    ) cur
    WHERE strpos(e.key, '.outputs.') > 0
        AND COALESCE(e.value ->> 'value_digest', '') = ''
        AND (cur.old_present IS DISTINCT FROM (cur.value IS NOT NULL)
            OR (cur.value IS NOT NULL AND (e.value -> 'value') IS DISTINCT FROM cur.value))
) changes ON true
WHERE i.deleted_at = 0
