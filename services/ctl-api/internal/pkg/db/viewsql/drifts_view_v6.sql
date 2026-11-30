/* per install, one sync row per deployable resource: component, sandbox, or stack.
   Columns follow the shared lifecycle rather than the resource kind, and
   resource_type says which table each id points at:
     resource_id            install_components / install_sandboxes / install_stacks
     expected_config_id     component_config_connections / app_sandbox_configs / app_configs
     expected_artifact_id   component_builds / app_sandbox_builds / install_stack_versions
     live_id                install_deploys / install_sandbox_runs / install_stack_versions
     live_artifact_id       component_builds / app_sandbox_builds / (unset)
     live_config_id         component_config_connections / app_sandbox_configs / app_configs
     attempt_id             install_deploys / install_sandbox_runs / (unset)
     attempt_workflow_id    install_workflows / install_workflows / install_workflows
     drift_check_id         install_deploys / install_sandbox_runs / (never scanned)
     drift_check_workflow_id  install_workflows / install_workflows / (never scanned)
   expected_state is not_in_config, no_build, pending (the artifact is still being produced),
   or ready. live_state is deployed, not_deployed, torn_down, or unknown.
   live_matches_expected is NULL when either side is missing, and always for sandboxes,
   whose comparison needs the config content check in Go.
   drift_check_id is set only when the newest scan of the live record found drift.
   live_source (stacks only) is recorded when the live version is the applied pointer,
   inferred when it was reconstructed for a legacy stack without one.
   Classification (in-sync / changes-not-applied / torn-down / disabled) stays in Go. */
SELECT
    drifted.*
FROM (
    SELECT
        'install_component' AS resource_type,
        ic.org_id,
        ic.install_id,
        ic.id AS resource_id,
        c.name AS resource_name,
        expected_config.id AS expected_config_id,
        sel.selected_build_id AS expected_artifact_id,
        live.id AS live_id,
        live.component_build_id AS live_artifact_id,
        live_config.id AS live_config_id,
        NULL AS live_source,
        live.applied_at AS live_applied_at,
        live.install_workflow_id AS live_workflow_id,
        last.id AS attempt_id,
        last.install_workflow_id AS attempt_workflow_id,
        CASE WHEN scan.status = 'drifted' THEN scan.id END AS drift_check_id,
        CASE WHEN scan.status = 'drifted' THEN scan.workflow_id END AS drift_check_workflow_id,
        st.expected_state,
        st.live_state,
        cmp.live_matches_expected
    FROM
        install_components ic
        JOIN installs i ON i.id = ic.install_id
        JOIN components c ON c.id = ic.component_id
        LEFT JOIN LATERAL (
            SELECT ec.id, ec.latest_build_id
            FROM component_config_connections ec
            WHERE i.app_config_id <> ''
                AND ec.app_config_id = i.app_config_id
                AND ec.component_id = ic.component_id
                AND ec.deleted_at = 0
            ORDER BY ec.created_at DESC, ec.id
            LIMIT 1
        ) expected_config ON true
        LEFT JOIN component_config_connections_selected_build_view_v1 sel ON sel.component_config_connection_id = expected_config.id
        LEFT JOIN component_builds expected_build ON expected_build.id = sel.selected_build_id
        LEFT JOIN component_builds latest_build ON latest_build.id = expected_config.latest_build_id
            AND latest_build.deleted_at = 0
        LEFT JOIN install_deploys_live_view_v1 live ON live.install_id = ic.install_id
            AND live.install_component_id = ic.id
            AND live.org_id = ic.org_id
        LEFT JOIN component_builds live_build ON live_build.id = live.component_build_id
        LEFT JOIN component_config_connections live_config ON live_config.id = live_build.component_config_connection_id
        LEFT JOIN LATERAL (
            SELECT
                d.id,
                d.created_at,
                d.type,
                d.install_workflow_id,
                COALESCE(NULLIF(d.status_v2 ->> 'status', ''), d.status) AS status,
                w.type AS workflow_type
            FROM install_deploys d
                LEFT JOIN install_workflows w ON w.id = d.install_workflow_id
            WHERE d.install_component_id = ic.id
                AND d.deleted_at = 0
                AND d.plan_only = false
                AND w.plan_only IS NOT TRUE
            ORDER BY d.created_at DESC, d.id DESC
            LIMIT 1
        ) last ON true
        LEFT JOIN LATERAL (
            SELECT d.id, w.id AS workflow_id, COALESCE(NULLIF(d.status_v2 ->> 'status', ''), d.status) AS status
            FROM install_deploys d
                JOIN install_workflows w ON w.id = d.install_workflow_id AND w.plan_only = true
            WHERE live.id IS NOT NULL
                AND d.install_component_id = ic.id
                AND d.deleted_at = 0
                AND d.component_build_id = live.component_build_id
                AND d.created_at >= COALESCE(live.applied_at, live.created_at)
                AND d.created_at >= COALESCE(last.created_at, '-infinity')
            ORDER BY d.created_at DESC, d.id DESC
            LIMIT 1
        ) scan ON true
        CROSS JOIN LATERAL (
            SELECT
                CASE
                    WHEN expected_config.id IS NULL THEN 'not_in_config'
                    WHEN sel.selected_build_id IS NOT NULL THEN 'ready'
                    WHEN COALESCE(NULLIF(latest_build.status_v2 ->> 'status', ''), latest_build.status) IN ('queued', 'planning', 'building') THEN 'pending'
                    ELSE 'no_build'
                END AS expected_state,
                CASE
                    WHEN last.type = 'teardown' AND last.status = 'inactive'
                        AND COALESCE(last.workflow_type, '') NOT IN ('input_update', 'component_disabled') THEN 'torn_down'
                    WHEN live.id IS NOT NULL THEN 'deployed'
                    WHEN COALESCE(NULLIF(ic.status_v2 ->> 'status', ''), ic.status) IN ('active', 'noop', 'error')
                        OR (COALESCE(NULLIF(ic.status_v2 ->> 'status', ''), ic.status, '') NOT IN ('inactive', 'deleted', 'disabled')
                            AND COALESCE(NULLIF(ic.health_status_v2 ->> 'status', ''), ic.health_status, '') NOT IN ('', 'not-applicable')) THEN 'unknown'
                    ELSE 'not_deployed'
                END AS live_state
        ) st
        CROSS JOIN LATERAL (
            SELECT
                CASE WHEN expected_build.source_identity ->> 'version' = '1'
                    AND expected_build.source_identity ->> 'coverage' = 'complete'
                    AND expected_build.source_identity ->> 'captured' = 'true'
                    AND COALESCE(expected_build.source_identity ->> 'config_checksum', '') <> ''
                    AND COALESCE(expected_build.source_identity ->> 'checksum', '') <> ''
                    AND NOT (COALESCE(expected_build.source_identity ->> 'digest', '') LIKE 'git:%'
                        AND COALESCE(expected_build.source_identity ->> 'inputs_recorded', '') <> 'true')
                THEN expected_build.source_identity ->> 'checksum' END AS expected_source,
                CASE WHEN live_build.source_identity ->> 'version' = '1'
                    AND live_build.source_identity ->> 'coverage' = 'complete'
                    AND live_build.source_identity ->> 'captured' = 'true'
                    AND COALESCE(live_build.source_identity ->> 'config_checksum', '') <> ''
                    AND COALESCE(live_build.source_identity ->> 'checksum', '') <> ''
                    AND NOT (COALESCE(live_build.source_identity ->> 'digest', '') LIKE 'git:%'
                        AND COALESCE(live_build.source_identity ->> 'inputs_recorded', '') <> 'true')
                THEN live_build.source_identity ->> 'checksum' END AS live_source
        ) eligible
        CROSS JOIN LATERAL (
            SELECT CASE WHEN live.id IS NULL OR sel.selected_build_id IS NULL THEN NULL ELSE COALESCE(
                sel.selected_build_id = live.component_build_id
                OR (COALESCE(expected_build.source_checksum, '') <> ''
                    AND expected_build.source_checksum = live_build.source_checksum
                    AND COALESCE(sel.checksum, '') <> ''
                    AND sel.checksum = live_config.checksum
                    AND COALESCE(eligible.expected_source, '') <> ''
                    AND eligible.expected_source = eligible.live_source
                    AND eligible.expected_source = expected_build.source_checksum)
                OR (expected_build.source_identity IS NULL
                    AND live_build.source_identity IS NULL
                    AND expected_build.source_digest LIKE 'sha256:%'
                    AND expected_build.source_digest = live_build.source_digest
                    AND COALESCE(sel.checksum, '') <> ''
                    AND sel.checksum = live_config.checksum),
                false) END AS live_matches_expected
        ) cmp
    WHERE
        ic.deleted_at = 0
        AND i.deleted_at = 0
    UNION ALL
    SELECT
        'install_sandbox' AS resource_type,
        i.org_id,
        sb.install_id,
        sb.id AS resource_id,
        'sandbox' AS resource_name,
        cfg.id AS expected_config_id,
        CASE WHEN a.builds_pinned THEN pin.id ELSE direct.id END AS expected_artifact_id,
        live.id AS live_id,
        COALESCE(NULLIF(live.app_sandbox_build_id, ''),
            CASE WHEN live_app.builds_pinned AND live_app.builds_locked THEN NULLIF(live_app.sandbox_build_id, '') END) AS live_artifact_id,
        live.app_sandbox_config_id AS live_config_id,
        NULL AS live_source,
        live.applied_at AS live_applied_at,
        live.install_workflow_id AS live_workflow_id,
        last.id AS attempt_id,
        last.install_workflow_id AS attempt_workflow_id,
        CASE WHEN scan.status = 'drifted' THEN scan.id END AS drift_check_id,
        CASE WHEN scan.status = 'drifted' THEN scan.install_workflow_id END AS drift_check_workflow_id,
        CASE WHEN cfg.id IS NULL THEN 'not_in_config'
            WHEN a.builds_pinned AND pin.id IS NULL
                AND COALESCE(NULLIF(pin_any.status_v2 ->> 'status', ''), pin_any.status) IN ('queued', 'planning', 'building') THEN 'pending'
            WHEN a.builds_pinned AND pin.id IS NULL THEN 'no_build'
            ELSE 'ready' END AS expected_state,
        CASE
            WHEN live.id IS NOT NULL THEN 'deployed'
            WHEN COALESCE(sb.app_config_ref ->> 'applied_config_by_id', '') = ''
                AND COALESCE(NULLIF(sb.status_v2 ->> 'status', ''), sb.status) = 'active' THEN 'unknown'
            ELSE 'not_deployed'
        END AS live_state,
        NULL::boolean AS live_matches_expected
    FROM
        install_sandboxes sb
        JOIN installs i ON i.id = sb.install_id AND i.deleted_at = 0
        LEFT JOIN app_configs a ON a.id = i.app_config_id
        LEFT JOIN app_sandbox_builds pin ON a.builds_pinned
            AND pin.id = NULLIF(a.sandbox_build_id, '')
            AND pin.app_id = a.app_id
            AND pin.deleted_at = 0
            AND pin.status = 'active'
        LEFT JOIN app_sandbox_builds pin_any ON a.builds_pinned
            AND pin_any.id = NULLIF(a.sandbox_build_id, '')
            AND pin_any.app_id = a.app_id
            AND pin_any.deleted_at = 0
        LEFT JOIN LATERAL (
            SELECT b.id
            FROM app_sandbox_builds b
            WHERE NOT a.builds_pinned
                AND b.app_config_id = a.id
                AND b.status = 'active'
                AND b.deleted_at = 0
            ORDER BY b.created_at DESC
            LIMIT 1
        ) direct ON true
        LEFT JOIN install_sandbox_runs_live_view_v1 live ON live.install_id = sb.install_id
            AND live.install_sandbox_id = sb.id
            AND live.org_id = i.org_id
        LEFT JOIN app_sandbox_configs live_cfg ON live_cfg.id = live.app_sandbox_config_id
        LEFT JOIN app_configs live_app ON live_app.id = live_cfg.app_config_id
        LEFT JOIN LATERAL (
            SELECT a.id
            FROM app_sandbox_configs a
            WHERE a.app_config_id = i.app_config_id
                AND a.deleted_at = 0
            ORDER BY a.created_at DESC
            LIMIT 1
        ) cfg ON true
        LEFT JOIN LATERAL (
            SELECT r.id, r.install_workflow_id, r.created_at
            FROM install_sandbox_runs r
                LEFT JOIN install_workflows w ON w.id = r.install_workflow_id AND w.deleted_at = 0
            WHERE r.install_sandbox_id = sb.id
                AND r.deleted_at = 0
                AND w.plan_only IS NOT TRUE
            ORDER BY r.created_at DESC, r.id DESC
            LIMIT 1
        ) last ON true
        LEFT JOIN LATERAL (
            SELECT r.id, r.install_workflow_id, r.status
            FROM install_sandbox_runs r
                JOIN install_workflows w ON w.id = r.install_workflow_id AND w.deleted_at = 0 AND w.plan_only
            WHERE r.install_sandbox_id = sb.id
                AND r.deleted_at = 0
            ORDER BY r.created_at DESC, r.id DESC
            LIMIT 1
        ) newest_scan ON true
        LEFT JOIN LATERAL (
            SELECT newest_scan.id, newest_scan.install_workflow_id, newest_scan.status
            FROM install_sandbox_runs r
            WHERE r.id = newest_scan.id
                AND live.id IS NOT NULL
                AND r.app_sandbox_config_id = live.app_sandbox_config_id
                AND (live.applied_at IS NULL OR r.created_at >= live.applied_at)
                AND (last.created_at IS NULL OR r.created_at >= last.created_at)
        ) scan ON true
    WHERE sb.deleted_at = 0
    UNION ALL
    SELECT
        'install_stack' AS resource_type,
        i.org_id,
        s.install_id,
        s.id AS resource_id,
        'stack' AS resource_name,
        desired.app_config_id AS expected_config_id,
        desired.id AS expected_artifact_id,
        live.id AS live_id,
        NULL AS live_artifact_id,
        live.app_config_id AS live_config_id,
        CASE WHEN live.id IS NULL THEN NULL
            WHEN live.id = s.app_config_ref ->> 'applied_config_by_id' THEN 'recorded'
            ELSE 'inferred' END AS live_source,
        CASE WHEN live.id = s.app_config_ref ->> 'applied_config_by_id'
            THEN (s.app_config_ref ->> 'applied_config_at')::timestamptz END AS live_applied_at,
        NULL AS live_workflow_id,
        NULL AS attempt_id,
        desired_wf.id AS attempt_workflow_id,
        NULL AS drift_check_id,
        NULL AS drift_check_workflow_id,
        CASE WHEN COALESCE(i.app_config_id, '') = '' THEN 'not_in_config'
            WHEN desired.id IS NULL THEN 'no_build'
            WHEN desired.status = 'generating' THEN 'pending'
            WHEN desired.status IN ('expired', 'cancelled') THEN 'no_build'
            ELSE 'ready' END AS expected_state,
        CASE
            WHEN live.id IS NOT NULL THEN 'deployed'
            WHEN desired.id IS NULL AND EXISTS (
                SELECT 1 FROM install_stack_versions x
                WHERE x.install_stack_id = s.id AND x.deleted_at = 0
            ) THEN 'unknown'
            ELSE 'not_deployed'
        END AS live_state,
        CASE WHEN live.id IS NULL OR desired.id IS NULL THEN NULL ELSE live.id = desired.id END AS live_matches_expected
    FROM
        install_stacks s
        JOIN installs i ON i.id = s.install_id AND i.deleted_at = 0
        LEFT JOIN install_stack_versions_live_view_v1 live ON live.install_id = s.install_id
            AND live.install_stack_id = s.id
        LEFT JOIN LATERAL (
            SELECT COALESCE(dup.id, v.id) AS id, COALESCE(dup.app_config_id, v.app_config_id) AS app_config_id,
                COALESCE(dup.status, v.status) ->> 'status' AS status
            FROM install_stack_versions v
                LEFT JOIN install_stack_versions dup ON v.status ->> 'status' = 'outdated'
                    AND dup.id = v.status -> 'metadata' ->> 'duplicate_of_version_id'
                    AND dup.install_stack_id = s.id AND dup.deleted_at = 0
            WHERE i.app_config_id <> '' AND v.install_stack_id = s.id AND v.app_config_id = i.app_config_id AND v.deleted_at = 0
            ORDER BY v.created_at DESC, v.id
            LIMIT 1
        ) desired ON true
        LEFT JOIN LATERAL (
            SELECT w.id FROM install_workflows w
                JOIN install_workflow_steps st ON st.install_workflow_id = w.id AND st.deleted_at = 0
            WHERE st.step_target_type = 'install_stack_versions' AND st.step_target_id = desired.id
                AND w.plan_only IS NOT TRUE AND w.deleted_at = 0
            ORDER BY w.created_at DESC, w.id LIMIT 1
        ) desired_wf ON true
    WHERE s.deleted_at = 0
) drifted
