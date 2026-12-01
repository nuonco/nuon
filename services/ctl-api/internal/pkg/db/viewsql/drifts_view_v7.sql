SELECT
    d.*,
    CASE
        WHEN inputs.inputs_state = 'changed' OR o.inputs_state = 'changed' THEN true
        WHEN o.inputs_state = 'in-sync' THEN false
    END AS inputs_drift,
    CASE o.outputs_state WHEN 'changed' THEN true WHEN 'in-sync' THEN false END AS outputs_drift
FROM drifted_objects_view_v6 d
LEFT JOIN install_resource_drifts_view_v1 inputs
    ON inputs.org_id = d.org_id AND inputs.install_id = d.install_id AND inputs.resource_id = d.resource_id
LEFT JOIN install_drift_sources_view_v1 sources
    ON sources.install_id = d.install_id
LEFT JOIN install_drift_observations o
    ON o.org_id = d.org_id AND o.install_id = d.install_id AND o.resource_id = d.resource_id
    AND o.source_version = sources.source_version
