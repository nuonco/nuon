/* each producer's outputs as install state reads them: the component's state deploy and the
   install's state sandbox run, merged by install_run_outputs_view_v1, and the install stack's
   decoded outputs hstore */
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
    SELECT ro.outputs
    FROM install_run_outputs_view_v1 ro
    WHERE ro.owner_type = p.owner_type AND ro.owner_id = p.source_id
    OFFSET 0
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
