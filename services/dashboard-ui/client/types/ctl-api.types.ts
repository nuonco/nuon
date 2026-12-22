import { components } from '@/types/nuon-oapi-v3'
import type { Interests as TInterests } from '@/components/interests/types'

export type TAppBranch = Omit<
  components['schemas']['app.AppBranch'],
  'configs' | 'latest_run'
> & {
  configs?: TAppBranchConfig[]
  latest_run?: TAppBranchRun
}
export type TAppBranchConfig = Omit<
  components['schemas']['app.AppBranchConfig'],
  'run_config'
> & {
  ignore_changes_regex?: string
  send_statuses_on_ignore?: boolean
  preview_config?: TAppBranchPreviewConfig
  run_config?: TAppBranchRunConfig
}
export type TAppBranchInstallGroup =
  components['schemas']['app.AppBranchInstallGroup']
export type TAppBranchRun = Omit<
  components['schemas']['app.AppBranchRun'],
  'metadata' | 'preview'
> & {
  awaiting_approval?: boolean
  preview?: TAppBranchRunPreview
  metadata?: TAppBranchRunMetadata
}

export type TAppBranchRunMode =
  | 'push'
  | 'all'
  | 'on_tag'
  | 'on_tag_prefix'
  | 'on_github_label'
  | 'manual_only'

export type TAppBranchRunConfig = {
  mode?: TAppBranchRunMode
  tag_prefix?: string
  github_label?: string
  paths?: string[]
  paths_ignore?: string[]
}

export type TAppBranchRunMetadata = {
  trigger?:
    | 'manual'
    | 'push'
    | 'pull_request'
    | 'tag'
    | 'github_label'
    | 'onboarding'
    | 'image_update'
  head_sha?: string
  git_ref?: string
  base_branch?: string
  pr_number?: number
  tag?: string
  github_label?: string
  is_draft?: boolean
  run_mode?: string
  tag_prefix?: string
}

export type TAppBranchRunPreviewMode =
  | 'none'
  | 'plan-only'
  | 'apply'
  | 'build-only'
export type TAppBranchRunPreviewSource = 'pr' | 'commit' | 'branch' | 'local'

export type TAppBranchPreviewConfig = {
  mode?: TAppBranchRunPreviewMode
  install_id?: string
  install_name?: string
  label_selector?: { match_labels?: Record<string, string> }
  set_statuses?: boolean
  comment?: boolean
  ignore_drafts?: boolean
}

export type TAppBranchPreviewOverride = {
  mode?: TAppBranchRunPreviewMode
  install_id?: string
}

export type TAppBranchRunPreview = {
  id?: string
  source?: TAppBranchRunPreviewSource
  mode?: TAppBranchRunPreviewMode
  install_id?: string
  install_name?: string
  git_ref?: string
  is_draft_mode?: boolean
  branch_preview_config?: TAppBranchPreviewConfig
  override_preview_config?: TAppBranchPreviewOverride
  resolved_preview_config?: TAppBranchPreviewConfig
  ignore_changes_regex?: string
  send_statuses_on_ignore?: boolean
}

export type TPreviewSourcePRLabel = {
  name: string
  color?: string
}

export type TPreviewSourcePR = {
  pr_number: number
  title: string
  head_sha: string
  head_ref: string
  url: string
  author?: string
  author_avatar_url?: string
  is_draft?: boolean
  labels?: TPreviewSourcePRLabel[]
  created_at?: string
  updated_at?: string
}

export type TPreviewSourceBranch = {
  name: string
  sha?: string
}

export type TPreviewSources = {
  pull_requests: TPreviewSourcePR[]
  branches: TPreviewSourceBranch[]
}

export type TPreviewRunRequest = {
  source: TAppBranchRunPreviewSource
  pr_number?: number
  git_ref?: string
  head_sha?: string
  mode?: TAppBranchRunPreviewMode
  install_id?: string
}
export type TCreateAppBranchRequest =
  components['schemas']['service.CreateAppBranchRequest']
export type TVCSBranch = { name: string }

export type TAppFleet = components['schemas']['service.AppFleetResponse']
export type TAppFleetSummary = components['schemas']['service.AppFleetSummary']
export type TAppFleetCounts = components['schemas']['service.AppFleetCounts']
export type TAppFleetBranch = components['schemas']['service.AppFleetBranch']
export type TAppFleetGroup = components['schemas']['service.AppFleetGroup']
export type TAppFleetInstall = components['schemas']['service.AppFleetInstall']
export type TAppFleetRollout = 'applied' | 'behind' | 'unknown'
export type TAppFleetRunnerFilter = 'active' | 'not-active'
export type TAppFleetFilters = {
  q?: string
  labels?: string
  health?: string
  runner_status?: TAppFleetRunnerFilter
  rollout?: TAppFleetRollout
  component_id?: string
}

export type TApp = components['schemas']['app.App'] & {
  // labels from the app config's default_labels, applied to every install
  default_labels?: Record<string, string>
}
export type TAppConfig = components['schemas']['app.AppConfig']
export type TAWSMarketplaceListing =
  components['schemas']['service.AWSMarketplaceListing']
export type TAWSMarketplaceDeliveryOption =
  components['schemas']['service.AWSMarketplaceDeliveryOption']
export type TAWSMarketplaceDrift =
  components['schemas']['service.AWSMarketplaceDrift']
export type TAWSMarketplaceChangeSet =
  components['schemas']['app.AppAWSMarketplaceChangeSet']
export type TAWSMarketplaceManagedListing =
  components['schemas']['app.AppAWSMarketplaceListing']
export type TAppInputConfig = components['schemas']['app.AppInputConfig']
export type TAppInput = components['schemas']['app.AppInput']
export type TAppRunnerConfig = components['schemas']['app.AppRunnerConfig']
export type TAppSandboxConfig = components['schemas']['app.AppSandboxConfig']
export type TAppKubernetesContextsConfig =
  components['schemas']['app.AppKubernetesContextsConfig']
export type TAppKubernetesContextConfig =
  components['schemas']['app.AppKubernetesContextConfig']
export type TAppSandboxBuild = {
  id: string
  created_by_id?: string
  created_by?: { email?: string }
  created_at?: string
  updated_at?: string
  org_id?: string
  app_id?: string
  app_branch_id?: string
  app_branch_run_id?: string
  app_branch_run?: TAppBranchRun
  app_config_id?: string
  app_sandbox_config_id?: string
  status?: string
  status_description?: string
  status_v2?: {
    status?: string
    status_human_description?: string
    metadata?: { [key: string]: unknown }
  }
  composite_error?: TCompositeError
  log_stream?: { id?: string; open?: boolean }
  runner_job?: TRunnerJob
  vcs_connection_commit?: TVCSCommit
}
// Policy types - manually defined as API schema may not be deployed yet
export type TAppPolicyType =
  | 'kubernetes_cluster'
  | 'terraform_module'
  | 'helm_chart'
  | 'kubernetes_manifest'
  | 'container_image'
  | 'sandbox'

export type TAppPolicyEngine = 'kyverno' | 'opa'

export type TAppPolicyConfig = {
  id?: string
  created_by_id?: string
  created_at?: string
  updated_at?: string
  org_id?: string
  app_id?: string
  app_config_id?: string
  app_policies_config?: string
  type?: TAppPolicyType
  engine?: TAppPolicyEngine
  name?: string
  contents?: string
  components?: string[]
  apply_on_teardown?: boolean
}

export type TAppPoliciesConfig = {
  id?: string
  created_by_id?: string
  created_at?: string
  updated_at?: string
  org_id?: string
  app_id?: string
  app_config_id?: string
  policies?: TAppPolicyConfig[]
}

export type TTriggerEventFilterEvaluation = {
  from?: string
  path?: string
  op?: string
  expected?: unknown
  selected?: unknown[]
  truncated?: boolean
  matched?: boolean
  error?: string
}

export type TTriggerEventRuleEvaluation = {
  rule_id?: string
  rule_name?: string
  app_id?: string
  event_type?: string
  allowed_event_types?: string[]
  event_type_matched?: boolean
  filters?: TTriggerEventFilterEvaluation[]
  matched?: boolean
}

export type TTriggerEventDispatch = {
  id?: string
  app_id?: string
  trigger_rule_id?: string
  target_type?: string
  target_id?: string
  status?: string
  attempts?: number
  error?: string
  result_resource_type?: string
  result_resource_id?: string
  workflow_id?: string
  install_id?: string
  runbook_id?: string
  runbook_name?: string
  created_at?: string
}

export type TTriggerEventWaiterMatch = {
  id?: string
  install_id?: string
  workflow_id?: string
  workflow_step_id?: string
  workflow_step_name?: string
  trigger_id?: string
  trigger_name?: string
  event_types?: string[]
  filters?: TTriggerFilter[]
  status?: string
  matched_event_id?: string
  matched_event_type?: string
  activated_at?: string
  matched_at?: string
  notified_at?: string
  runbook_run_id?: string
  runbook_id?: string
  runbook_name?: string
}

export type TTriggerEventDispatchRetryResponse = {
  dispatch_id?: string
  retry_id?: string
}

export type TTriggerEvent = {
  id?: string
  trigger_id?: string
  trigger_name?: string
  external_id?: string
  source?: string
  event_type?: string
  occurred_at?: string
  received_at?: string
  payload?: unknown
  headers?: Record<string, string[]>
  raw_body_sha256?: string
  payload_sha256?: string
  raw_body_size?: number
  raw_content_type?: string
  payload_content_type?: string
  secret_key_id?: string
  routing_status?: string
  routing_error?: string
  routing_started_at?: string
  routing_completed_at?: string
  match_count?: number
  waiter_match_count?: number
  dispatch_count?: number
  match_explanations?: TTriggerEventRuleEvaluation[]
  explanations_truncated?: boolean
  dispatches?: TTriggerEventDispatch[]
  dispatches_truncated?: boolean
  waiter_matches?: TTriggerEventWaiterMatch[]
}

export type TTriggerEventPage = {
  items?: TTriggerEvent[]
  next_cursor?: string
}

export type TTriggerEventDispatchPage = {
  items?: TTriggerEventDispatch[]
  next_cursor?: string
}

export type TTriggerEventReplayResponse = {
  event_id?: string
  replay_id?: string
}

export type TTriggerEventRaw = {
  raw_body_base64?: string
  raw_body_sha256?: string
  raw_body_size?: number
  raw_content_type?: string
}

export type TTriggerAuthType =
  | 'none'
  | 'hmac'
  | 'api_key'
  | 'basic'
  | 'bearer_jwt'
  | 'sns_signature'

export type TTriggerEnvelope = 'none' | 'pubsub_push' | 'cloudevents' | 'sns'

export type TEventFieldSelector = { header?: string; payload?: string }

export type TTriggerAuthConfig = {
  header?: string
  prefix?: string
  encoding?: string
  algorithm?: string
  username?: string
  issuer?: string
  audience?: string[]
  topic_arn?: string
  expected_email?: string
  expected_subject?: string
}

export type TTriggerSecret = {
  id?: string
  key_id?: string
  created_at?: string
  not_before?: string
  expires_at?: string
  revoked_at?: string
  last_used_at?: string
}

export type TTrigger = {
  id?: string
  created_at?: string
  name?: string
  description?: string
  preset?: string
  auth_type?: TTriggerAuthType
  auth_config?: TTriggerAuthConfig
  envelope?: TTriggerEnvelope
  type_from?: TEventFieldSelector
  id_from?: TEventFieldSelector
  status?: string
  last_event_at?: string
  secrets?: TTriggerSecret[]
}

export type TCreateTriggerBody = {
  name: string
  description?: string
  preset?: string
  secret?: string
  auth_type?: TTriggerAuthType
  auth_config?: TTriggerAuthConfig
  envelope?: TTriggerEnvelope
}

export type TCreateTriggerResponse = {
  trigger?: TTrigger
  ingress_url?: string
  key_id?: string
  secret?: string
}

export type TTriggerIngressURLResponse = { ingress_url?: string }

export type TRotateTriggerIngressResponse = {
  trigger?: TTrigger
  ingress_url?: string
}

export type TRotateTriggerSecretResponse = {
  trigger?: TTrigger
  key_id?: string
  secret?: string
}

export type TRevokeTriggerSecretResponse = { revoked_at?: string }

export type TRevealTriggerSecretResponse = {
  key_id?: string
  secret?: string
}

export type TEventTypeFacet = { event_type?: string; count?: number }

export type TTriggerFilter = {
  from?: string
  path?: string
  op?: string
  value?: unknown
}

export type TTriggerRule = {
  id?: string
  name?: string
  app_id?: string
  app_name?: string
  app_config_id?: string
  app_branch_id?: string
  app_branch_name?: string
  runbook_id?: string
  runbook_name?: string
  install_name?: string
  input_mappings?: Record<string, string>
  event_types?: string[]
  filters?: TTriggerFilter[]
  target_type?: string
  enabled?: boolean
  valid_from?: string
  valid_to?: string
  force?: boolean
  plan_only?: boolean
}

export type TPolicyReport = components['schemas']['app.PolicyReport']
export type TPolicyReportOwnerType =
  components['schemas']['app.PolicyReportOwnerType']
export type TPolicyResult = components['schemas']['app.PolicyResult']
export type TPolicyViolation = components['schemas']['app.PolicyViolation']
export type TPolicyInputRef = components['schemas']['app.PolicyInputRef']

export type TPolicyAnalyticsSummary =
  components['schemas']['service.PolicyAnalyticsSummary']
export type TPolicyAnalyticsTimeseries =
  components['schemas']['service.PolicyAnalyticsTimeseries']
export type TTimeseriesBucket =
  components['schemas']['service.TimeseriesBucket']
export type TSeriesPoint = components['schemas']['service.SeriesPoint']
export type TPolicyAnalyticsBreakdown =
  components['schemas']['service.PolicyAnalyticsBreakdown']
export type TBreakdownEntry = components['schemas']['service.BreakdownEntry']

export type TComponent = components['schemas']['app.Component']
export type TComponentConfig =
  components['schemas']['app.ComponentConfigConnection']
export type TComponentType = components['schemas']['app.ComponentType']

export type TSignatureVerification =
  components['schemas']['signature.Verification']
export type TSignatureAuthority = components['schemas']['signature.Authority']
export type TSignatureAuthorityType =
  components['schemas']['signature.AuthorityType']

export type TComponentBuild = components['schemas']['app.ComponentBuild']
export type TBuild = TComponentBuild & {
  app_branch_run?: TAppBranchRun
  org_id: string
  build_runner_job_id?: string | null
}

export type TOrg = components['schemas']['app.Org']
export type TOrgInvite = components['schemas']['app.OrgInvite']
export type TOrgSignupOffer = components['schemas']['app.OrgSignupOffer']
export type TSignupOffer = components['schemas']['account.SignupOffer']
export type TOrgInviteBinding = components['schemas']['app.OrgInviteBinding']
export type TResourceKind = components['schemas']['permissions.ResourceKind']
// Hand-written mirror of app.OrgFeatureInfo: the generated schema lags until
// the next SDK regen, and the dashboard reads `deprecated` before then.
export type TOrgFeatureInfo = {
  name: string
  description: string
  forced?: boolean
}
export type TOrgMember = components['schemas']['app.OrgMember']
export type TOrgMemberStatus = components['schemas']['app.OrgMemberStatus']
export type TOrgStats = {
  install_names: string[]
  app_count: number
  install_count: number
}

// `interests` and `match` are both stamped `swaggertype:"object"` on the
// Go side, so the auto-generated SDK shape is a generic object. Re-cast
// each to its hand-written mirror at the API boundary so dashboard code
// can read webhook.match.installs?.ids without casting through any. See
// client/components/match/types.ts for SubscriptionMatch.
export type TWebhook = Omit<
  components['schemas']['service.CurrentOrgWebhookResponse'],
  'interests' | 'match'
> & {
  interests?: TInterests
  match?: TSubscriptionMatch
}
export type TCreateWebhookBody = Omit<
  components['schemas']['service.CreateCurrentOrgWebhookRequest'],
  'interests' | 'match'
> & {
  interests?: TInterests
  match?: TSubscriptionMatch
}

export type TOIDCTrustPolicy = components['schemas']['app.OIDCTrustPolicy']
export type TCreateOIDCTrustPolicyBody =
  components['schemas']['service.CreateOIDCTrustPolicyRequest']
export type TUpdateOIDCTrustPolicyBody =
  components['schemas']['service.UpdateOIDCTrustPolicyRequest']

export type TSlackInstallation = components['schemas']['app.SlackInstallation']
export type TSlackInstallationStatus =
  components['schemas']['app.SlackInstallationStatus']
export type TSlackOrgLink = components['schemas']['app.SlackOrgLink']
export type TSlackOrgLinkStatus =
  components['schemas']['app.SlackOrgLinkStatus']
// `interests` and `match` are both stamped `swaggertype:"object"` on the
// Go side, so the generated SDK shape is a generic object. Re-cast each
// to its hand-written mirror at the API boundary so dashboard code can
// read sub.match.installs?.ids without casting through any. See
// client/components/match/types.ts for SubscriptionMatch.
export type TSlackChannelSubscription = Omit<
  components['schemas']['app.SlackChannelSubscription'],
  'interests' | 'match'
> & {
  interests?: TInterests
  match?: TSubscriptionMatch
}
export type TSlackInstallURLResponse =
  components['schemas']['service.GetInstallURLResponse']
export type TSlackChannel = components['schemas']['client.Conversation']
export type TSlackChannelsResponse =
  components['schemas']['service.ListChannelsResponse']
// `interests` and `match` are both stamped `swaggertype:"object"` on the
// Go side, so the generated SDK shape is a generic object. Re-cast both at
// the API boundary so callers get type-checked payloads. SubscriptionMatch
// is the TypeScript mirror of pkg/labels.SubscriptionMatch — see
// client/components/match/types.ts.
export type TCreateSlackChannelSubscriptionBody = Omit<
  components['schemas']['service.CreateChannelSubscriptionRequest'],
  'interests' | 'match'
> & {
  interests?: TInterests
  match?: TSubscriptionMatch
}

// Re-export SubscriptionMatch under a `T`-prefixed alias so dashboard
// types stay in one place. The picker / helpers import the raw type from
// '@/components/match/types' directly to avoid a re-import dance.
export type TSubscriptionMatch =
  import('@/components/match/types').SubscriptionMatch

export type TInstallSandbox = components['schemas']['app.InstallSandbox']

// Mirrors app.PhoneHomeAuthStatus in ctl-api. Every field is optional: the API omits
// a timestamp that has not happened yet.
export type TPhoneHomeAuthStatus = {
  provisioned_at?: string
  last_verified_at?: string
  last_rejected_at?: string
}

export type TInstall = Omit<
  components['schemas']['app.Install'],
  'lifecycle_phase' | 'sandbox'
> & {
  app?: components['schemas']['app.App']
  created_by?: components['schemas']['app.Account']
  gcp_account?: { project_id?: string; region?: string }
  // label values written with the {{ .nuon.* }} interpolation syntax, keyed by
  // label key; `labels` holds their rendered values
  label_templates?: Record<string, string>
  // labels inherited from the app config's default_labels; read-only per install
  app_default_labels?: Record<string, string>
  lifecycle_phase?: {
    phase?: string
    description?: string
  }
  org_id?: string
  phone_home_auth?: TPhoneHomeAuthStatus
  sandbox?: TInstallSandbox
}
export type TInstallAzureAccount = components['schemas']['app.AzureAccount']
export type TInstallAwsAccount = components['schemas']['app.AWSAccount']
export type TInstallComponent =
  components['schemas']['app.InstallComponent'] & {
    org_id?: string
    install_deploys?: Array<TInstallDeploy>
  }
export type TInstallEvent = Omit<
  components['schemas']['app.InstallEvent'],
  'payload'
> & {
  payload: string
}
export type TInstallRoles = components['schemas']['app.InstallRoles']
export type TInstallRoleUsage = components['schemas']['app.InstallRoleUsage']
export type TInstallInputs = components['schemas']['app.InstallInputs']
export type TInstallComponentOutputs = Record<string, string>
export type TInstallConfig = components['schemas']['app.InstallConfig']
export type TInstallTelemetrySettings =
  components['schemas']['service.InstallTelemetrySettings']
export type TManagedServiceAccount =
  components['schemas']['app.ManagedServiceAccount']
export type TInstallAuditLog = components['schemas']['app.InstallAuditLog']
export type TDriftedObject = components['schemas']['app.DriftedObject']
export type TInstallResource =
  components['schemas']['app.InstallComponentResourceState'] & {
    // read-time annotation, ships ahead of codegen
    removed_from_config?: boolean
  }
export type THelmRelease = components['schemas']['app.HelmRelease']

// component health timelines - manually defined, ctl-api endpoints ship ahead of codegen
export type THealthTimelineDay = {
  date: string
  health: string
  unhealthy_seconds: number
  degraded_seconds: number
  unknown_seconds: number
  observed_seconds: number
}

export type TInstallHealthTimelineComponent = {
  install_component_id: string
  component_id?: string
  component_name: string
  component_type?: TComponentType
  current_health: string
  uptime_percent: number
  observed_seconds?: number
}

export type TInstallHealthcheck = {
  action_id: string
  name: string
  status: string
  last_run_at?: string
  workflow_id?: string
}

export type TInstallStatusAxis = {
  status?: string
  status_human_description?: string
  created_at_ts?: number
  metadata?: {
    counts?: Record<string, number>
    cluster_access_error?: string
    config_drift?: number
  }
}

export type TInstallStatus = {
  deployments?: TInstallStatusAxis
  resources?: TInstallStatusAxis
  health_checks?: TInstallStatusAxis
}

export type TInstallHealthTimeline = {
  days: number
  uptime_percent: number
  observed_seconds: number
  current_health: string
  cluster_access_error?: string
  components?: TInstallHealthTimelineComponent[]
  healthchecks?: TInstallHealthcheck[]
  daily?: THealthTimelineDay[]
}

export type TInstallComponentHealthTransition = {
  from_health: string
  to_health: string
  message?: string
  root_resource_kind?: string
  root_resource_namespace?: string
  root_resource_name?: string
  correlated_deploy_id?: string
  diagnosis?: string
  observed_at: string
}

export type TInstallComponentHealthTimeline = {
  days: number
  uptime_percent: number
  observed_seconds: number
  current_health: string
  daily?: THealthTimelineDay[]
  transitions?: TInstallComponentHealthTransition[]
}

export type TCompositeErrorSeverity =
  components['schemas']['compositeerrors.Severity']
export type TCompositeErrorSection =
  components['schemas']['compositeerrors.Section']
export type TCompositeErrorSectionKind =
  components['schemas']['compositeerrors.SectionKind']
export type TCompositeError =
  components['schemas']['compositeerrors.CompositeErrorData']

export type TInstallDeploy = components['schemas']['app.InstallDeploy'] & {
  org_id: string
}
export type TDeploy = TInstallDeploy
export type TInstallDeployPlanIntermediateData = {
  nuon: {
    app: { id: string; secrets: Record<string, string> }
    components: Record<
      string,
      {
        outputs: Record<string, string>
      }
    >
    install: {
      internal_domain: string
      public_domain: string
      inputs: Record<string, string>
      sandbox: {
        outputs: {
          account: {
            id: string
            region: string
          }
          cluster: {
            arn: string
            certificate_authority_data: string
            cluster_security_group_id: string
            endpoint: string
            name: string
            node_security_group_id: string
            oidc_issuer_url: string
            platform_version: string
            status: string
          }
          ecr: {
            registry_id: string
            registry_url: string
            repository_arn: string
            repository_name: string
            repository_url: string
          }
          internal_domain: {
            name: string
            nameservers: string[]
            zone_id: string
          }
          public_domain: {
            name: string
            nameservers: string[]
            zone_id: string
          }
          runner: {
            odr_iam_role_arn: string
            runner_iam_role_arn: string
          }
          vpc: {
            azs: string[]
            cidr: string
            default_security_group_id: string
            id: string
            name: string
            private_subnet_cidr_blocks: string[]
            private_subnet_ids: string[]
            public_subnet_cidr_blocks: string[]
            public_subnet_ids: string[]
          }
        }
      }
    }
  }
}
export type TInstallDeployPlan = {
  actual: {
    waypoint_plan: {
      waypoint_job: {
        hcl_config: string
      }
      variables: {
        intermediate_data: TInstallDeployPlanIntermediateData
      }
    }
  }
}

export type TSandboxType = 'terraform' | 'pulumi'
export type TPulumiRuntime = 'go' | 'nodejs' | 'python'

export type TSandboxConfig = components['schemas']['app.AppSandboxConfig'] & {
  cloud_platform?: string
}

export type TCreateAppSandboxConfigBody =
  components['schemas']['service.CreateAppSandboxConfigRequest']

export type TSandboxRun = Omit<
  components['schemas']['app.InstallSandboxRun'],
  'app_sandbox_config'
> & {
  org_id: string
  app_sandbox_config?: TSandboxConfig
}

export type TVCSConnection = components['schemas']['app.VCSConnection']
export type TVCSGitHub = components['schemas']['app.ConnectedGithubVCSConfig']
export type TVCSGit = components['schemas']['app.PublicGitVCSConfig']
export type TVCSCommit = components['schemas']['app.VCSConnectionCommit']
export type TVCSConnectionStatus = {
  status: 'active' | 'suspended' | 'unknown'
  github_install_id: string
  account: {
    login: string
    id: number
    type: string
  } | null
  suspended_at: string | null
  suspended_by: {
    login: string
    id: number
  } | null
  permissions: Record<string, string>
  repository_selection: 'all' | 'selected'
  checked_at: string
  error?: string
}
export type TVCSConnectionRepo = {
  id: number
  owner_id: number
  name: string
  full_name: string
  description?: string
  private: boolean
  fork: boolean
  html_url: string
  default_branch: string
  updated_at: string
}
export type TVCSConnectionReposResponse = {
  repositories: TVCSConnectionRepo[]
  total_count: number
}

export type TCloudConnectionPreset =
  | 'stacks'
  | 'ecr'
  | 'gar'
  | 'acr'
  | 'custom'
  | 'aws-marketplace-seller'

export type TCloudConnection = {
  id: string
  org_id: string
  created_at: string
  updated_at: string
  name: string
  platform: 'aws' | 'gcp' | 'azure'
  target_id: string
  principal: string
  default_region?: string
  gcp_project_number?: string
  azure_tenant_id?: string
  azure_registry_id?: string
  azure_registry_login_server?: string
  status: 'pending' | 'verified' | 'error'
  status_message?: string
  last_verified_at?: string
  verification_requested_at?: string
  verification_in_progress: boolean
  preset: TCloudConnectionPreset
  used_by: { installs: number; image_repositories?: number }
  setup: {
    issuer_url: string
    subject: string
    audience: string
    trust_policy: Record<string, unknown>
    permissions_policy?: Record<string, unknown>
    permissions_cli?: string
    terraform: string
    cli: string
    cloudformation?: string
    preset: TCloudConnectionPreset
  }
}

export type TCloudConnectionSummary = Omit<TCloudConnection, 'setup'>

export type TAppVCSConnection = {
  id: string
  github_account_name: string
  status?: string
}

export type TAppVCSConnectionRepo = Pick<
  TVCSConnectionRepo,
  'name' | 'full_name' | 'private' | 'default_branch'
>

export type TAppVCSConnectionReposResponse = {
  repositories: TAppVCSConnectionRepo[]
}

export type TAppCloudConnection = Pick<
  TCloudConnection,
  'id' | 'name' | 'platform' | 'preset' | 'status' | 'target_id'
>

export type TCloudConnectionSetup = TCloudConnection['setup']

export type TImageRepository = {
  id: string
  org_id: string
  platform: TCloudConnection['platform']
  repository: string
  image_url_prefix: string
  cloud_connection_id: string
  cloud_connection: Pick<
    TCloudConnection,
    | 'id'
    | 'name'
    | 'platform'
    | 'preset'
    | 'target_id'
    | 'default_region'
    | 'principal'
    | 'status'
    | 'azure_registry_login_server'
  >
  created_at: string
  updated_at: string
}

export type TCreateImageRepositoryRequest = {
  cloud_connection_id: string
  repository: string
}

export type TCreateCloudConnectionRequest = Pick<
  TCloudConnection,
  | 'name'
  | 'platform'
  | 'target_id'
  | 'principal'
  | 'preset'
  | 'default_region'
  | 'gcp_project_number'
  | 'azure_tenant_id'
  | 'azure_registry_id'
  | 'azure_registry_login_server'
> & {
  ecr_repository_arns?: string[]
  gar_repositories?: string[]
  acr_repositories?: string[]
}

export type TVCSWebhookSubscription = {
  id: string
  created_at: string
  updated_at: string
  vcs_connection_id: string
  github_install_id: string
  github_hook_id?: number
  webhook_url?: string
  status?: TCompositeStatus
}

export type TOTELLog = components['schemas']['app.OtelLogRecord']

export type TRunnerGroup = components['schemas']['app.RunnerGroup']
export type TRunnerGroupSettings =
  components['schemas']['app.RunnerGroupSettings']
export type TRunnerGroupType = components['schemas']['app.RunnerGroupType']
export type TRunner = components['schemas']['app.Runner']
export type TRunnerJob = components['schemas']['app.RunnerJob']
export type TRunnerHealthCheck = components['schemas']['app.RunnerHealthCheck']
export type TRunnerHeartbeat = components['schemas']['app.RunnerHeartBeat']
export type TRunnerMngHeartbeat = {
  build: TRunnerHeartbeat
  install: TRunnerHeartbeat
  mng: TRunnerHeartbeat
  org: TRunnerHeartbeat
}
export type TRunnerSettings = components['schemas']['app.RunnerGroupSettings']
export type TRunnerJobPlan = Record<string, any>
export type TRunnerProcess = components['schemas']['app.RunnerProcess'] & {
  labels?: string[]
}
export type TRunnerProcessShutdown =
  components['schemas']['app.RunnerProcessShutdown']

export type TLogStream = components['schemas']['app.LogStream']

// otel spans (Phase 4 spans endpoint — defined manually until ctl-api ships
// the schema; the wire shape mirrors the runner -> ctl-api ingestion record).
export type TSpan = {
  span_id: string
  parent_span_id?: string
  trace_id?: string
  name: string
  start_time: string
  end_time: string
  duration_ns: number
  status_code?: 'Ok' | 'Error' | 'Unset' | string
  status_message?: string
  attributes?: Record<string, string>
  scope_name?: string
  service_name?: string
}

// old action workflows types
export type TActionWorkflow = components['schemas']['app.ActionWorkflow']
export type TActionConfig = components['schemas']['app.ActionWorkflowConfig']
export type TActionConfigStep =
  components['schemas']['app.ActionWorkflowStepConfig']
export type TActionConfigTrigger =
  components['schemas']['app.ActionWorkflowTriggerConfig']
export type TActionConfigTriggerType =
  components['schemas']['app.ActionWorkflowTriggerType']
export type TInstallActionWorkflowRun =
  components['schemas']['app.InstallActionWorkflowRun']
export type TInstallActionWorkflow =
  components['schemas']['app.InstallActionWorkflow']

// new action types
export type TAction = components['schemas']['app.ActionWorkflow']
export type TInstallActionRun =
  components['schemas']['app.InstallActionWorkflowRun']
export type TInstallActionRunStep =
  components['schemas']['app.InstallActionWorkflowRunStep']
export type TInstallAction = components['schemas']['app.InstallActionWorkflow']

export type TReadme = components['schemas']['service.Readme']
export type TStackServiceAccount =
  components['schemas']['service.StackServiceAccountResponse']

export type TWaitlist = components['schemas']['app.Waitlist']

export type TRoleBinding = components['schemas']['app.RoleBinding']
export type TRoleDefinition = components['schemas']['app.RoleDefinition']
export type TRoleDefinitionView =
  components['schemas']['authz.RoleDefinitionView']
export type TRoleAssignmentMetadata =
  components['schemas']['authz.RoleAssignmentMetadata']
export type TAccountAccess = components['schemas']['account.AccountAccess']
export type TAccessBinding = components['schemas']['account.AccessBinding']
export type TAccessCapability =
  components['schemas']['account.AccessCapability']
export type TAccessAssignment =
  components['schemas']['account.AccessAssignment']
export type TSetAccountAccessRequest =
  components['schemas']['account.SetAccountAccessRequest']
export type TAccessErrorResponse =
  components['schemas']['service.AccessErrorResponse']

export type TAccount = components['schemas']['app.Account']

export type TServiceAccountManagement = 'user' | 'system' | 'all'

export type TServiceAccountOwnership =
  components['schemas']['service.ServiceAccountOwnership']

export type TServiceAccount = Omit<
  components['schemas']['service.ServiceAccount'],
  'managed_service_account'
> & {
  managed_service_account?: TServiceAccountOwnership | null
}
export type TInvite = components['schemas']['app.OrgInvite']

export interface TStaticToken {
  id: string
  name?: string
  role?: string
  account_id?: string
  created_by_id?: string
  token_type?: string
  expires_at?: string
  issued_at?: string
  created_at?: string
  updated_at?: string
}

export interface TCreateStaticTokenResponse {
  id?: string
  api_token?: string
}

export type TToken = components['schemas']['service.TokenResponse']

export interface TCreateTokenBody {
  account_id: string
  name?: string
  duration?: string
  invalidate?: boolean
}

export interface TCreateTokenResponse {
  id?: string
  name?: string
  account_id?: string
  expires_at?: string
  created_at?: string
  token?: string
}

export interface TRoleInfo {
  id?: string
  org_id?: string
  role_type: string
  title?: string
  description?: string
  applies_to?: string[]
  managed?: boolean
}

export type TRoleContext =
  | 'team'
  | 'service_account'
  | 'api_token'
  | 'oidc_trust_policy'

export type TCreateServiceAccountBody =
  components['schemas']['service.CreateServiceAccountRequest']

export interface TUpdateServiceAccountBody {
  name: string
}

export interface TUserJourneyStep {
  name: string
  title: string
  complete: boolean
  completed_at: string | null
  completion_method: 'auto' | 'manual' | 'cli' | 'api' | null
  completion_source: 'dashboard' | 'cli' | 'api' | 'system' | null
  metadata: Record<string, any>
}

export interface TUserJourney {
  name: string
  title: string
  steps: TUserJourneyStep[]
}

export type TInstallWorkflow = components['schemas']['app.Workflow']
export type TInstallWorkflowStep = components['schemas']['app.WorkflowStep']
export type TWorkflow = components['schemas']['app.Workflow']
export type TWorkflowType = components['schemas']['app.WorkflowType']
export type TWorkflowStep = components['schemas']['app.WorkflowStep'] & {
  status?: TCompositeStatus
  log_stream?: { id?: string; open?: boolean }
  links?: {
    event_wait?: TWorkflowStepEventWait
    [key: string]: unknown
  }
}
export type TWorkflowStepEventWait = {
  id?: string
  status?: 'active' | 'matched' | 'cancelled' | 'expired'
  trigger_id?: string
  trigger_name?: string
  event_types?: string[]
  filters?: TTriggerFilter[]
  matched_event_id?: string
  matched_event_type?: string
  activated_at?: string
  matched_at?: string
  notified_at?: string
  cancelled_at?: string
  expired_at?: string
}
export type TWorkflowStepApproval =
  components['schemas']['app.WorkflowStepApproval']
export type TWorkflowStepApprovalResponse = { type: string } & any
export type TWorkflowStepApprovalType =
  components['schemas']['app.WorkflowStepApprovalType']
export type TWorkflowResponse = components['schemas']['app.WorkflowResponse']

export type TAppSecretConfig = components['schemas']['app.AppSecretConfig']
export type TAppSecretsConfig = components['schemas']['app.AppSecretsConfig']

export type TInstallResourceSyncStatusResource =
  components['schemas']['service.InstallResourceSyncStatusResource']
export type TInstallResourceDrift =
  components['schemas']['service.InstallResourceDrift']
export type TInstallResourceSyncStatusCategory =
  components['schemas']['service.InstallResourceSyncStatusCategory']
export type TInstallResourceSyncStatusResourceKind =
  components['schemas']['service.InstallResourceSyncStatusResourceKind']
export type TInstallResourceSyncStatusPlan =
  components['schemas']['service.InstallResourceSyncStatusPlan']
export type TInstallResourceSyncStatusOrigin =
  components['schemas']['service.InstallResourceSyncStatusOrigin']
export type TResolveInstallDriftBody =
  components['schemas']['service.ResolveInstallDriftRequest']
export type TInstallReconcile = components['schemas']['service.InstallReconcile']
export type TSetFreezeBody = components['schemas']['service.SetInstallReconcileFreezeRequest']
export type TFreezeHistory = components['schemas']['syncstatus.FreezeHistory']
export type TReconcileHistory = components['schemas']['service.ReconcileHistory']
export type TInstallReconcileMode = 'off' | 'manual' | 'continuous'
export type TInstallReconcileWorkflowRef =
  components['schemas']['service.InstallReconcileWorkflowRef']
export type TInstallReconcileResource =
  components['schemas']['service.InstallReconcileResource']
export type TInstallReconcileRun =
  components['schemas']['service.InstallReconcileRun']
export type TInstallReconcilePhase =
  components['schemas']['service.InstallReconcilePhase']
export type TStartInstallReconcileBody =
  components['schemas']['service.StartInstallReconcileRequest']
export type TRestartInstallReconcileBody =
  components['schemas']['service.RestartInstallReconcileCycleRequest']
export type TReconcileCycleResponse =
  components['schemas']['service.ReconcileCycleResponse']
export type TSetInstallReconcileModeBody =
  components['schemas']['service.SetInstallReconcileModeRequest']

export type TInstallStack = components['schemas']['app.InstallStack']
export type TInstallStackVersion =
  components['schemas']['app.InstallStackVersion']
export type TInstallStackVersionRun =
  components['schemas']['app.InstallStackVersionRun']
export type TInstallStackOutputs =
  components['schemas']['app.InstallStackOutputs']
export type TAppStackConfig = components['schemas']['app.AppStackConfig']
export type TCustomNestedStack =
  components['schemas']['config.CustomNestedStack']
export type TStackType = components['schemas']['app.StackType']
export type TStackDeploymentScope =
  components['schemas']['app.StackDeploymentScope']

export type TInstallAppConfigVersion =
  components['schemas']['app.InstallAppConfigVersion']

export type TInstallAppBranchConnection =
  components['schemas']['app.InstallAppBranchConnection']

export type TInstallConfigVersion = {
  id: string
  created_at: string
  install_config_sync_id: string
  install_id: string
  install_name: string
  file_path?: string
  created: boolean
  status?: { status: string; status_human_description?: string }
  diff?: unknown
  metadata?: Record<string, string>
  install_config_sync?: TInstallConfigSync
}

export type TInstallConfigSync = {
  id: string
  created_at: string
  install_id?: string
  app_branch_id: string
  app_branch_run_id?: string
  triggered_by: string
  status?: { status: string; status_human_description?: string }
  versions?: TInstallConfigVersion[]
  vcs_connection_commit?: {
    sha?: string
    message?: string
    author_name?: string
    author_email?: string
  }
}

// install config diff tree (from pkg/config/diff)
export type TConfigDiffKey = {
  op: 'add' | 'remove' | 'change' | 'noop' | ''
  diff: string
  before?: string
  after?: string
}

export type TConfigDiffNode = {
  key: string
  diff?: TConfigDiffKey
  children?: TConfigDiffNode[]
}

export type TInstallGroupRun = components['schemas']['app.InstallGroupRun']
export type TInstallGroupRunInstall =
  components['schemas']['app.InstallGroupRunInstall']

export type TAPIVersion = {
  ui: { version: string; git_ref: string }
  api: { version: string; git_ref: string }
}

export type TTerraformWorkspaceState =
  components['schemas']['app.TerraformWorkspaceStateJSON']
export type TTerraformWorkspaceLock =
  components['schemas']['app.TerraformWorkspaceLock']
export type TTerraformState = {
  format_version: string
  terraform_version: string
  values: {
    outputs?: {
      [key: string]: {
        sensitive: boolean
        value: any
        type: string
      }
    }
    root_module?: {
      resources?: Array<{
        address: string
        mode: string
        type: string
        name: string
        provider_name: string
        schema_version: number
        values: Record<string, any>
        sensitive_values: Record<string, any>
      }>
      child_modules?: Array<{
        resources?: Array<{
          address: string
          mode: string
          type: string
          name: string
          provider_name: string
          schema_version: number
          index?: number | string
          values: Record<string, any>
          sensitive_values: Record<string, any>
          depends_on?: string[]
        }>
        address?: string
      }>
    }
  }
}

export type TAvailableRole = components['schemas']['service.AvailableRole']
export type TAvailableRolesResponse =
  components['schemas']['service.AvailableRolesResponse']
export type TOperationType = components['schemas']['app.OperationType']
export type TPrincipalType = 'component' | 'sandbox' | 'action'

export type TCompositeStatus = components['schemas']['app.CompositeStatus'] & {
  composite_error?: TCompositeError
}

export type TOnboarding = components['schemas']['app.Onboarding']
export type TExampleApp = components['schemas']['service.ExampleApp']
export type TCompleteOrganizationStepRequest =
  components['schemas']['service.CompleteOrganizationStepRequest']
export type TCompleteYourStackStepRequest =
  components['schemas']['service.CompleteYourStackStepRequest']
export type TCompleteInstallStepRequest =
  components['schemas']['service.CompleteInstallStepRequest']

export type TMe = {
  id: string
  email: string
  identities: Array<{
    picture?: string
    name?: string
  }>
  [key: string]: any
}
// TODO(nnnnat): use the generated type once it is ready
// components['schemas']['service.AuthMeResponse']

export type TCLIConfig = components['schemas']['service.CLIConfig']

export type TAppInstallConfigSync = {
  id: string
  created_at: string
  app_id: string
  triggered_by: string
  queue_signal_id?: string
  queue_id?: string
  workflow_id?: string
  workflow?: TWorkflow
  status?: {
    status: string
    status_human_description?: string
    metadata?: Record<string, unknown>
  }
  vcs_connection_commit?: {
    sha?: string
    message?: string
    author_name?: string
  }
  install_config_syncs?: TInstallConfigSync[]
  install_creation_approval?: TInstallCreationApproval
}

export type TAppInstallsConfig = {
  id: string
  created_at: string
  app_id: string
  vcs_type: 'connected' | 'public'
  vcs_connection_id?: string
  repo: string
  branch: string
  directory: string
  source: 'config' | 'ui'
}

export type TInstallCreationApproval = {
  id: string
  created_at: string
  app_id: string
  app_install_config_sync_id: string
  proposed_installs: Array<{
    name: string
    file_path: string
    config: unknown
  }>
  status: 'pending' | 'approved' | 'denied'
  approved_at?: string
  approved_by_id?: string
}

// Install updates — hand types (endpoint not yet in generated spec)
export type TInstallUpdateImpactReason = {
  from: string
  edge: string
}

export type TInstallUpdateComponentDiff = {
  component_id: string
  component_name?: string
  component_type?: string
  old_checksum?: string
  new_checksum?: string
  old_build_id?: string
  new_build_id?: string
  build_changed?: boolean
  impact_reasons?: TInstallUpdateImpactReason[]
}

export type TInstallUpdateDiff = {
  added: TInstallUpdateComponentDiff[]
  removed: TInstallUpdateComponentDiff[]
  changed: TInstallUpdateComponentDiff[]
  unchanged: TInstallUpdateComponentDiff[]
  sandbox_changed?: boolean
  sandbox_build_changed?: boolean
  stack_changed?: boolean
  stack_impacts?: string[]
  stack_impact_reasons?: TInstallUpdateImpactReason[]
}

export type TInstallAppConfigUpdate = {
  version: TInstallAppConfigVersion
  diff?: TInstallUpdateDiff
}

export type TInstallUpdate = {
  id: string
  type: 'app_config' | 'inputs' | 'stack' | 'install_config'
  created_at: string
  created_by_id?: string
  workflow_id?: string
  app_config?: TInstallAppConfigUpdate
  inputs?: {
    input_config_id?: string
    keys: string[]
  }
  stack?: {
    version_id: string
    status: TCompositeStatus
    role_diff?: unknown
    input_diff?: unknown
    run_type?: string
  }
  install_config?: {
    version: TInstallConfigVersion
  }
}

export type TInstallUpdatesResponse = {
  updates: TInstallUpdate[]
  current_app_branch_run?: TAppBranchRun
  page: number
  limit: number
  has_more: boolean
}

// ─── Install deployments ──────────────────────────────────────────────────────

export type TInstallDeploymentRecordType =
  | 'provision'
  | 'reprovision'
  | 'sandbox_reprovision'
  | 'app_branch_update'
  | 'component_deploy'
  | 'image_update'
  | 'stack_update'
  | 'install_config_update'
  | 'deprovision'
  | 'sandbox_deprovision'

export type TInstallDeploymentStatus =
  | 'active'
  | 'pending'
  | 'queued'
  | 'in-progress'
  | 'retrying'
  | 'approved'
  | 'approval-awaiting'
  | 'failed-pending-retry'
  | 'cancelled'
  | 'error'
  | 'warn'
  | 'deprovisioned'
  | 'unknown'
  | 'success'

export type TInstallDeploymentChangeScope =
  | 'stack'
  | 'sandbox'
  | 'component'
  | 'image'
  | 'app_branch'
  | 'install_config'
  | 'workflow'

export type TInstallDeploymentConfigChange = {
  path: string
  operation: 'add' | 'remove' | 'change'
  previous_value?: string
  next_value?: string
  is_redacted?: boolean
}

export type TInstallDeploymentChangeGroup = {
  id: string
  scope: TInstallDeploymentChangeScope
  label: string
  resource_name?: string
  summary: string
  changes: TInstallDeploymentConfigChange[]
  file_diff?: string
  diff_language?: 'toml' | 'yaml' | 'json' | 'diff'
}

export type TInstallDeploymentAffectedResources = {
  stack?: boolean
  sandbox?: boolean
  components: string[]
  images: string[]
}

export type TInstallDeploymentRecord = {
  id: string
  type: TInstallDeploymentRecordType
  status: TInstallDeploymentStatus
  created_at: string
  title: string
  summary: string
  workflow?: {
    id: string
    name: string
    type: string
  }
  app_branch?: {
    id: string
    name: string
    run_id?: string
    sha?: string
  }
  component_name?: string
  image?: {
    repository: string
    previous_tag?: string
    next_tag: string
  }
  affected_resources: TInstallDeploymentAffectedResources
  change_groups: TInstallDeploymentChangeGroup[]
}

export type TInstallDeploymentStepSummary = {
  id: string
  name?: string
  status?: string
  idx?: number
  group_idx?: number
  group_retry_idx?: number
  retried?: boolean
  execution_type?: string
  step_target_type?: string
  component_name?: string
  approval_response_id?: string
  policy?: {
    deny_count: number
    warn_count: number
    skipped_by_policy?: boolean
    first_warn_message?: string
  }
}

export type TInstallDeploymentSummary = {
  id: string
  type: TInstallDeploymentRecordType
  title: string
  created_at: string
  status: TInstallDeploymentStatus
  activity?: string
  finished?: boolean
  steps: TInstallDeploymentStepSummary[]
}

export type TInstallDeploymentsResponse = {
  deployments: TInstallDeploymentRecord[]
  page: number
  offset: number
  limit: number
  has_more: boolean
}

export type TInstallDeploymentSourceDiff =
  components['schemas']['service.InstallDeploymentSourceDiff']

export type TInstallDeploymentSummariesResponse = {
  deployments: TInstallDeploymentSummary[]
  page: number
  offset: number
  limit: number
  has_more: boolean
  next_cursor?: string
  total?: number
}

export type TInstallActivityType = 'action_run' | 'runbook_run' | 'policy_check'

export type TInstallActivity = {
  id: string
  type: TInstallActivityType
  status: string
  created_at: string
  title: string
  summary: string
  actor?: TAccount
  workflow?: {
    id: string
    type: string
    name: string
  }
  action?: {
    run_id: string
    action_workflow_id?: string
    name?: string
    trigger_type?: string
    trigger?: TInstallActionRun['trigger']
    adhoc?: boolean
  }
  runbook?: {
    run_id: string
    runbook_id?: string
    name?: string
  }
  policy?: {
    report_id: string
    owner_type: string
    owner_id: string
    component_name?: string
    deny_count: number
    warn_count: number
    pass_count: number
  }
}

export type TInstallActivityResponse = {
  activity: TInstallActivity[]
  page: number
  offset: number
  limit: number
  has_more: boolean
  next_cursor?: string
}

export type TInstallOverview =
  components['schemas']['service.InstallOverviewResponse']
export type TInstallBranchTracking =
  components['schemas']['service.InstallBranchTracking']
export type TInstallOverviewCommit =
  components['schemas']['service.InstallOverviewCommit']
