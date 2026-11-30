WITH resources AS (
    SELECT
        d.resource_type, d.org_id, d.install_id, d.resource_id,
        i.app_config_id,
        CASE WHEN d.resource_type = 'install_component' THEN bc.app_config_id END AS build_config_id,
        COALESCE(lc.app_config_id, sc.app_config_id) AS live_config_id,
        ld.app_config_id AS live_install_config_id,
        COALESCE(ld.applied_inputs_digest, ls.applied_inputs_digest) AS applied_digest,
        COALESCE(ad.planned_inputs_digest, ars.planned_inputs_digest) AS planned_digest
    FROM drifted_objects_view_v6 d
    JOIN installs i ON i.id = d.install_id AND i.org_id = d.org_id AND i.deleted_at = 0
    LEFT JOIN component_builds b ON d.resource_type = 'install_component' AND b.id = d.expected_artifact_id
    LEFT JOIN component_config_connections bc ON bc.id = b.component_config_connection_id
    LEFT JOIN install_deploys ld ON d.resource_type = 'install_component' AND ld.id = d.live_id
    LEFT JOIN component_builds lb ON lb.id = ld.component_build_id
    LEFT JOIN component_config_connections lc ON lc.id = lb.component_config_connection_id
    LEFT JOIN install_sandbox_runs ls ON d.resource_type = 'install_sandbox' AND ls.id = d.live_id
    LEFT JOIN app_sandbox_configs sc ON sc.id = ls.app_sandbox_config_id
    LEFT JOIN install_deploys ad ON d.resource_type = 'install_component' AND ad.id = d.attempt_id
    LEFT JOIN install_sandbox_runs ars ON d.resource_type = 'install_sandbox' AND ars.id = d.attempt_id
    WHERE d.resource_type IN ('install_component', 'install_sandbox')
)
SELECT
    r.resource_type, r.org_id, r.install_id, r.resource_id,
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
    sensitive.values AS sensitive_inputs
FROM resources r
LEFT JOIN install_input_snapshots snap ON snap.install_id = r.install_id
    AND snap.org_id = r.org_id AND snap.digest = r.applied_digest AND r.applied_digest <> ''
LEFT JOIN install_input_snapshots planned ON planned.install_id = r.install_id
    AND planned.org_id = r.org_id AND planned.digest = r.planned_digest AND r.planned_digest <> ''
LEFT JOIN LATERAL (
    SELECT ii.id, ii.values
    FROM install_inputs ii
    WHERE ii.install_id = r.install_id AND ii.org_id = r.org_id AND ii.deleted_at = 0
    ORDER BY ii.created_at DESC, ii.id DESC
    LIMIT 1
) latest ON true
LEFT JOIN LATERAL (
    SELECT COALESCE(hstore(array_agg(ai.name), array_agg(COALESCE(ai."default", ''))), ''::hstore) AS values
    FROM app_inputs ai
    WHERE ai.deleted_at = 0 AND ai.app_input_config_id = (
        SELECT aic.id FROM app_input_configs aic
        WHERE aic.app_config_id = r.app_config_id AND aic.deleted_at = 0
        ORDER BY aic.created_at DESC, aic.id DESC LIMIT 1
    )
) current_defaults ON true
LEFT JOIN LATERAL (
    SELECT COALESCE(hstore(array_agg(ai.name), array_agg(COALESCE(ai."default", ''))), ''::hstore) AS values
    FROM app_inputs ai
    WHERE ai.deleted_at = 0 AND r.build_config_id <> r.app_config_id AND ai.app_input_config_id = (
        SELECT aic.id FROM app_input_configs aic
        WHERE aic.app_config_id = r.build_config_id AND aic.deleted_at = 0
        ORDER BY aic.created_at DESC, aic.id DESC LIMIT 1
    )
) build_defaults ON true
LEFT JOIN LATERAL (
    SELECT COALESCE(hstore(array_agg(k), array_agg(COALESCE(
        CASE WHEN latest.id IS NOT NULL AND current_defaults.values ? k THEN
            COALESCE(NULLIF(latest.values -> k, ''), NULLIF(current_defaults.values -> k, ''))
        END,
        NULLIF(build_defaults.values -> k, ''),
        ''
    ))), ''::hstore) AS values
    FROM unnest(akeys(COALESCE(snap.values, ''::hstore) || COALESCE(planned.values, ''::hstore))) k
) desired ON true
LEFT JOIN LATERAL (
    SELECT COALESCE(hstore(array_agg(DISTINCT ai.name), array_agg(DISTINCT ai.name)), ''::hstore) AS values
    FROM app_inputs ai
    JOIN app_input_configs aic ON aic.id = ai.app_input_config_id
    WHERE ai.sensitive AND aic.org_id = r.org_id AND (
        aic.app_config_id IN (r.app_config_id, r.build_config_id, r.live_config_id, r.live_install_config_id)
        OR EXISTS (
            SELECT 1 FROM install_inputs ii
            WHERE ii.install_id = r.install_id AND ii.org_id = r.org_id
                AND ii.app_input_config_id = aic.id
        )
    )
) sensitive ON true
