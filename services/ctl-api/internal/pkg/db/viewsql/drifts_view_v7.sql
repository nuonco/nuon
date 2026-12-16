SELECT
    drifted.*,
    CASE inputs.inputs_state WHEN 'changed' THEN true WHEN 'in-sync' THEN false END AS inputs_drift,
    CASE outputs.outputs_state WHEN 'changed' THEN true WHEN 'in-sync' THEN false END AS outputs_drift
FROM install_resource_state_view_v1 drifted
LEFT JOIN inputs_drift_view_v1 inputs
    ON inputs.org_id = drifted.org_id AND inputs.install_id = drifted.install_id AND inputs.resource_id = drifted.resource_id
LEFT JOIN install_output_drifts_view_v1 outputs
    ON outputs.org_id = drifted.org_id AND outputs.install_id = drifted.install_id AND outputs.resource_id = drifted.resource_id
