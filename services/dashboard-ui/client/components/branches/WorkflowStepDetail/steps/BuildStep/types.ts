// The "stack" row in a build step's metadata. Not part of the OpenAPI spec.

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
