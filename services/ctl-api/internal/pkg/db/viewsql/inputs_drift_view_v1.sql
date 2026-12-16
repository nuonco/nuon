WITH resources AS (
    SELECT
        'install_component' AS resource_type, ic.org_id, ic.install_id, ic.id AS resource_id,
        i.app_config_id,
        bc.app_config_id AS build_config_id,
        lc.app_config_id AS live_config_id,
        ld.app_config_id AS live_install_config_id,
        ld.applied_inputs_digest AS applied_digest,
        ad.planned_inputs_digest AS planned_digest
    FROM install_components ic
    JOIN installs i ON i.id = ic.install_id AND i.org_id = ic.org_id AND i.deleted_at = 0
    JOIN components c ON c.id = ic.component_id
    LEFT JOIN LATERAL (
        SELECT ec.id
        FROM component_config_connections ec
        WHERE i.app_config_id <> ''
            AND ec.app_config_id = i.app_config_id
            AND ec.component_id = ic.component_id
            AND ec.deleted_at = 0
        ORDER BY ec.created_at DESC, ec.id
        LIMIT 1
    ) expected_config ON true
    LEFT JOIN component_config_connections_selected_build_view_v1 sel ON sel.component_config_connection_id = expected_config.id
    LEFT JOIN component_builds b ON b.id = sel.selected_build_id
    LEFT JOIN component_config_connections bc ON bc.id = b.component_config_connection_id
    LEFT JOIN install_deploys_live_view_v1 ld ON ld.install_id = ic.install_id
        AND ld.install_component_id = ic.id AND ld.org_id = ic.org_id
    LEFT JOIN component_builds lb ON lb.id = ld.component_build_id
    LEFT JOIN component_config_connections lc ON lc.id = lb.component_config_connection_id
    LEFT JOIN LATERAL (
        SELECT d.planned_inputs_digest
        FROM install_deploys d
        LEFT JOIN install_workflows w ON w.id = d.install_workflow_id
        WHERE d.install_component_id = ic.id
            AND d.deleted_at = 0
            AND d.plan_only = false
            AND w.plan_only IS NOT TRUE
        ORDER BY d.created_at DESC, d.id DESC
        LIMIT 1
    ) ad ON true
    WHERE ic.deleted_at = 0
    UNION ALL
    SELECT
        'install_sandbox' AS resource_type, i.org_id, sb.install_id, sb.id AS resource_id,
        i.app_config_id,
        NULL::text AS build_config_id,
        sc.app_config_id AS live_config_id,
        NULL::text AS live_install_config_id,
        ls.applied_inputs_digest AS applied_digest,
        ars.planned_inputs_digest AS planned_digest
    FROM install_sandboxes sb
    JOIN installs i ON i.id = sb.install_id AND i.deleted_at = 0
    LEFT JOIN install_sandbox_runs_live_view_v1 ls ON ls.install_id = sb.install_id
        AND ls.install_sandbox_id = sb.id AND ls.org_id = i.org_id
    LEFT JOIN app_sandbox_configs sc ON sc.id = ls.app_sandbox_config_id
    LEFT JOIN LATERAL (
        SELECT r.planned_inputs_digest
        FROM install_sandbox_runs r
        LEFT JOIN install_workflows w ON w.id = r.install_workflow_id AND w.deleted_at = 0
        WHERE r.install_sandbox_id = sb.id
            AND r.deleted_at = 0
            AND w.plan_only IS NOT TRUE
        ORDER BY r.created_at DESC, r.id DESC
        LIMIT 1
    ) ars ON true
    WHERE sb.deleted_at = 0
)
SELECT
    r.resource_type, i.org_id, i.id AS install_id, r.resource_id,
    snap.values AS live_inputs,
    desired.values AS desired_inputs,
    CASE
        WHEN snap.values IS NULL THEN 'unknown'
        WHEN slice(desired.values, akeys(snap.values)) = snap.values THEN 'in-sync'
        ELSE 'changed'
    END AS inputs_state,
    planned.values AS planned_inputs,
    CASE
        WHEN planned.values IS NULL THEN 'unknown'
        WHEN slice(desired.values, akeys(planned.values)) = planned.values THEN 'in-sync'
        ELSE 'changed'
    END AS planned_inputs_state,
    r.sensitive_inputs
FROM installs i
LEFT JOIN LATERAL (
    SELECT ii.id, ii.values
    FROM install_inputs ii
    WHERE ii.install_id = i.id AND ii.org_id = i.org_id AND ii.deleted_at = 0
    ORDER BY ii.created_at DESC, ii.id DESC
    LIMIT 1
) latest ON true
CROSS JOIN LATERAL (
    WITH scoped AS MATERIALIZED (
        SELECT * FROM resources WHERE install_id = i.id AND org_id = i.org_id
    ), configs AS (
        SELECT app_config_id FROM scoped
        UNION
        SELECT build_config_id FROM scoped WHERE build_config_id IS NOT NULL
    ), defaults AS MATERIALIZED (
        SELECT c.app_config_id, hstore(array_agg(ai.name), array_agg(COALESCE(ai."default", ''))) AS values
        FROM configs c
        JOIN app_inputs ai ON ai.deleted_at = 0 AND ai.app_input_config_id = (
            SELECT aic.id FROM app_input_configs aic
            WHERE aic.app_config_id = c.app_config_id AND aic.deleted_at = 0
            ORDER BY aic.created_at DESC, aic.id DESC LIMIT 1
        )
        GROUP BY c.app_config_id
    ), relevant_configs AS MATERIALIZED (
        SELECT aic.id, aic.app_config_id, history.app_input_config_id IS NOT NULL AS historical
        FROM app_input_configs aic
        LEFT JOIN (
            SELECT DISTINCT app_input_config_id FROM install_inputs
            WHERE install_id = i.id AND org_id = i.org_id
        ) history ON history.app_input_config_id = aic.id
        WHERE aic.org_id = i.org_id AND (
            history.app_input_config_id IS NOT NULL OR aic.app_config_id IN (
                SELECT app_config_id FROM configs
                UNION ALL SELECT live_config_id FROM scoped
                UNION ALL SELECT live_install_config_id FROM scoped
            )
        )
    ), sensitive AS MATERIALIZED (
        SELECT DISTINCT ai.name, c.app_config_id, c.historical
        FROM relevant_configs c
        JOIN app_inputs ai ON ai.app_input_config_id = c.id AND ai.sensitive
    )
    SELECT s.*, current_defaults.values AS current_defaults, build_defaults.values AS build_defaults,
        COALESCE((
            SELECT hstore(array_agg(DISTINCT name), array_agg(DISTINCT name)) FROM sensitive
            WHERE historical OR app_config_id IN (s.app_config_id, s.build_config_id, s.live_config_id, s.live_install_config_id)
        ), ''::hstore) AS sensitive_inputs
    FROM scoped s
    LEFT JOIN defaults current_defaults ON current_defaults.app_config_id = s.app_config_id
    LEFT JOIN defaults build_defaults ON build_defaults.app_config_id = s.build_config_id AND s.build_config_id <> s.app_config_id
) r
LEFT JOIN install_input_snapshots snap ON snap.install_id = r.install_id
    AND snap.org_id = r.org_id AND snap.digest = r.applied_digest AND r.applied_digest <> ''
LEFT JOIN install_input_snapshots planned ON planned.install_id = r.install_id
    AND planned.org_id = r.org_id AND planned.digest = r.planned_digest AND r.planned_digest <> ''
LEFT JOIN LATERAL (
    SELECT COALESCE(hstore(array_agg(k), array_agg(COALESCE(
        CASE WHEN latest.id IS NOT NULL AND r.current_defaults ? k THEN
            COALESCE(NULLIF(latest.values -> k, ''), NULLIF(r.current_defaults -> k, ''))
        END,
        NULLIF(r.build_defaults -> k, ''),
        ''
    ))), ''::hstore) AS values
    FROM unnest(akeys(COALESCE(snap.values, ''::hstore) || COALESCE(planned.values, ''::hstore))) k
) desired ON true
WHERE i.deleted_at = 0
