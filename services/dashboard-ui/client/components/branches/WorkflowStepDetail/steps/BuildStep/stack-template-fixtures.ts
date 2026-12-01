// Typed contract for the app branch stack template feature. This is the API
// contract Phases 1-4 of plans/app-branch-stacks.md build against: it names
// the shape of the "stack" row in a build step's metadata, the endpoint
// response for GET /v1/apps/{app_id}/configs/{app_config_id}/stack-template,
// and the install-side link to a shared template. None of these types are
// wired to a real API client yet — ctl-api and the SDKs are Phase 1.

export type TStackTemplatePlatform = 'aws' | 'azure' | 'gcp'

export type TStackTemplateRowStatus =
  | 'queued'
  | 'in-progress'
  | 'success'
  | 'skipped'
  | 'error'

// The metadata entry a "building components and sandbox" / "package app
// version" step adds next to its component and sandbox rows.
export interface TStackTemplateBuildRow {
  component_id: 'stack'
  component_type: 'stack'
  component_name: string
  status: TStackTemplateRowStatus
  platform?: TStackTemplatePlatform
  // Set when the template was built or reused from an earlier run in the
  // same app, never for a skipped or failed row.
  download_url?: string
  // 'no_changes' marks a row reused from the app config's base run.
  change_reason?: 'no_changes' | 'source_changed' | 'config_changed'
  // Present only when status is 'skipped' and the config is not shareable —
  // names the field or condition that blocked parametrization.
  skip_reason?: string
  // Present only when status is 'error'.
  error_message?: string
  build_id?: string
}

export type TStackTemplateParameterSource =
  | 'install'
  | 'runner'
  | 'phone_home'
  | 'config'

export interface TStackTemplateParameter {
  name: string
  type: string
  secret: boolean
  source: TStackTemplateParameterSource
}

// GET /v1/apps/{app_id}/configs/{app_config_id}/stack-template
export interface TAppStackTemplate {
  id: string
  app_config_id: string
  app_branch_run_id: string
  platform: TStackTemplatePlatform
  status: TStackTemplateRowStatus
  // Present only when status is 'skipped'.
  skip_reason?: string
  checksum?: string
  // CloudFormation/ARM template URL. Unset for GCP, which records tfvars
  // instead of a template (see install_tfvars_url on the install-side shape).
  template_url?: string
  download_url?: string
  parameters: TStackTemplateParameter[]
  created_at: string
}

// The install's link to a shared template, or the reason it fell back to a
// per-install render.
export interface TInstallStackTemplateLink {
  app_stack_template_id?: string
  parameter_values?: Record<string, string>
  // Set only when the install could not use the shared template.
  fallback_reason?: string
}
