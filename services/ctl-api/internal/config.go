package internal

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/go-playground/validator/v10"

	"github.com/nuonco/nuon/pkg/aws/credentials"
	"github.com/nuonco/nuon/pkg/services/config"
	"github.com/nuonco/nuon/pkg/urlpolicy"
	"github.com/nuonco/nuon/pkg/workflows/worker"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/ociregistrytoken"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/orgfeatures"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/urlprefix"
)

//nolint:gochecknoinits
func init() {
	config.RegisterDefault("http_address", "0.0.0.0")
	config.RegisterDefault("state_telemetry_level", "summary")

	// ports
	config.RegisterDefault("http_port", "8081")
	config.RegisterDefault("internal_http_port", "8082")
	config.RegisterDefault("runner_http_port", "8083")
	config.RegisterDefault("stack_http_port", "8093")
	config.RegisterDefault("auth_http_port", "8084")
	config.RegisterDefault("admin_dashboard_http_port", "8087")
	config.RegisterDefault("slack_http_port", "8089")
	config.RegisterDefault("mcp_http_port", "8088")
	config.RegisterDefault("nuonctl_mcp_http_port", "8091")
	config.RegisterDefault("embedded_registry_enabled", false)
	config.RegisterDefault("embedded_registry_http_port", "8094")
	config.RegisterDefault("embedded_registry_internal_http_port", "8095")
	config.RegisterDefault("embedded_registry_drain_timeout", "5m")
	config.RegisterDefault("embedded_registry_storage_region", "us-west-2")
	// Slack secrets: dev-only insecure defaults so the slack-libs FX module
	// (statejwt.New) and signing.Middleware construction don't fail boot
	// when no SLACK_* env is set. Prod overrides via env. Same pattern as
	// nuon_auth_session_key. Other slack_* keys (client_id, client_secret,
	// oauth_redirect_url) are only consumed inside handlers, so an unset
	// value there fails the OAuth request — not boot.
	config.RegisterDefault("slack_signing_secret", "insecure-slack-signing-secret-for-dev-only")
	config.RegisterDefault("slack_state_jwt_secret", "insecure-slack-state-jwt-secret-for-dev-only")
	config.RegisterDefault("worker_healthcheck_port", "8086")
	config.RegisterDefault("worker_healthcheck_enabled", true)

	// defaults for psql database
	config.RegisterDefault("db_region", "us-west-2")
	config.RegisterDefault("db_port", 5432)
	config.RegisterDefault("db_user", "ctl_api")
	config.RegisterDefault("db_name", "ctl_api")
	config.RegisterDefault("db_max_connections", 12)

	// defaults for clickhouse database
	config.RegisterDefault("clickhouse_db_read_timeout", "10s")
	config.RegisterDefault("clickhouse_db_write_timeout", "10s")
	config.RegisterDefault("clickhouse_db_dial_timeout", "1s")

	// defaults for kafka
	config.RegisterDefault("kafka_enabled", false)
	config.RegisterDefault("kafka_brokers", "localhost:9092")
	config.RegisterDefault("kafka_security_protocol", "PLAINTEXT")
	config.RegisterDefault("kafka_produce_timeout", "5s")
	// kafka_client_id is deliberately not defaulted: it is derived per-process
	// from service_name/service_type/service_deployment unless set explicitly.
	// Group names must keep the ctl-api prefix — the KafkaUser ACL grants group
	// access by prefix, so a name outside it fails authorization at join, which
	// presents as a hang rather than an error because the client retries.
	config.RegisterDefault("kafka_consumer_group_prefix", "ctl-api-consumer")
	// consumer flush cadence: each fetch (and so each ClickHouse insert) waits
	// until min_bytes accumulate or max_wait elapses, whichever comes first.
	// min_bytes is the target batch/part size; max_wait caps latency and, at low
	// volume, bounds the insert rate to ~1 per partition per interval.
	config.RegisterDefault("kafka_consumer_fetch_max_wait", "5s")
	config.RegisterDefault("kafka_consumer_fetch_min_bytes", 256*1024)
	// Ceilings on a single fetch, capping how much a consumer can buffer before
	// decode. Left unset, franz-go allows 50MiB per broker with unbounded fetch
	// concurrency. See pkg/kafka/consumer.go for the arithmetic; overridden
	// per-deployment for the higher-volume consumers.
	config.RegisterDefault("kafka_consumer_fetch_max_bytes", 8*1024*1024)
	config.RegisterDefault("kafka_consumer_fetch_max_partition_bytes", 2*1024*1024)
	config.RegisterDefault("kafka_consumer_max_concurrent_fetches", 2)
	// A handler call is bounded by clickhouse_db_write_timeout (10s) for the
	// main insert, plus — only when decode() hit a bad record — up to
	// kafka_produce_timeout (5s) trying the dead-letter topic before its own
	// clickhouse_db_write_timeout-bounded fallback. Worst realistic case is
	// ~25s (5s + 10s + 10s); 60s leaves a healthy margin above that without
	// being so loose it stops meaning anything. Real p95 CREATE latency
	// against these tables is well under 1s (see
	// plans/08-kafka-phase5-consumer-hardening.md), so tripping this at all
	// means a genuine stuck handler, not ordinary backend slowness.
	config.RegisterDefault("kafka_consumer_liveness_timeout", "60s")
	// Not 8086 (worker_healthcheck_port) — that server is always on locally
	// too, and consumer + worker run side by side under `nuonctl dev`.
	config.RegisterDefault("consumer_healthcheck_port", "8090")

	// defaults for app
	config.RegisterDefault("github_app_key_secret_name", "ctl-api-github-app-key")
	config.RegisterDefault("sandbox_artifacts_base_url", "https://nuon-artifacts.s3.us-west-2.amazonaws.com/sandbox")

	// debug options
	config.RegisterDefault("debug_enable_query_collector", false)
	config.RegisterDefault("query_collector_disabled_tables", "")

	// defaults for sandbox mode
	config.RegisterDefault("sandbox_mode_sleep", "5s")
	// if sandbox_enable_runners is set to true, all jobs require that you process them via a runner, which means
	// running an org runner during seeding and then install runners, etc.
	config.RegisterDefault("sandbox_mode_enable_runners", false)
	config.RegisterDefault("enable_support_users", false)
	config.RegisterDefault("runner_plan_registry_credentials", true)

	// runner defaults; per-cloud overrides avoid cross-cloud egress against AWS ECR's pull quota.
	config.RegisterDefault("runner_container_image_url", "public.ecr.aws/p7e3r5y0/runner")
	config.RegisterDefault("runner_container_image_url_gcp", "us-west1-docker.pkg.dev/nuon-public/runner/runner")
	config.RegisterDefault("runner_container_image_url_azure", "")
	config.RegisterDefault("runner_container_image_verification_mode", "warn")
	config.RegisterDefault("runner_container_image_signature_issuer", "https://token.actions.githubusercontent.com")
	config.RegisterDefault("runner_container_image_signature_identity_regexp", `^https://github\.com/nuonco/nuon/\.github/workflows/service\.yml@refs/heads/main$`)
	config.RegisterDefault("runner_api_url", "http://localhost:8083")
	config.RegisterDefault("stack_api_url", "http://localhost:8093")
	config.RegisterDefault("azure_runner_auth_audience", "")
	config.RegisterDefault("public_api_url", "http://localhost:8081")
	config.RegisterDefault("marketplace_public_url", "")
	config.RegisterDefault("oidc_issuer_url", "")
	config.RegisterDefault("temporal_url", "https://app.nuon.co")
	config.RegisterDefault("telemetry_jwks", "")
	config.RegisterDefault("telemetry_jwt_issuer", "")
	config.RegisterDefault("telemetry_relay_endpoint", "")

	// Body caps. The runner API carries Terraform state uploads (largest seen ~15 MB on the wire);
	// the public API's largest legitimate bodies are GitHub webhooks (largest seen ~5 MB).
	config.RegisterDefault("max_request_size", 16<<20)
	config.RegisterDefault("runner_max_request_size", 32<<20)
	config.RegisterDefault("max_request_duration", time.Second*30)

	config.RegisterDefault("app_repository_name_template", "%s/%s")
	config.RegisterDefault("app_region", "us-west-2")

	config.RegisterDefault("aws_cloudformation_stack_template_bucket_region", "us-east-1")
	config.RegisterDefault("blob_storage_provider", "s3")
	config.RegisterDefault("org_creation_email_allow_list", "nuon.co")
	config.RegisterDefault("server_side_sync_min_cli_version", "0.19.1102")
	config.RegisterDefault("temporal_dataconverter_large_payload_size", 1024*128)
	config.RegisterDefault("large_payload_type", "blob")

	config.RegisterDefault("temporal_blob_s3_prefix", "temporal-blobs/")
	config.RegisterDefault("temporal_blob_cache_dir", "/tmp/temporal-blobs")
	config.RegisterDefault("temporal_blob_cache_max_count", 10000)
	config.RegisterDefault("temporal_blob_cache_max_size_mb", 1024)
	config.RegisterDefault("temporal_blob_s3_timeout", "30s")

	config.RegisterDefault("forced_enabled_features", "")
	config.RegisterDefault("auto_enabled_features", "")
	config.RegisterDefault("enable_httpbin_debug_endpoints", false)
	config.RegisterDefault("enable_endpoint_auditing", false)
	config.RegisterDefault("org_default_user_journeys_enabled", false)
	config.RegisterDefault("evaluation_journey_enabled", true)
	config.RegisterDefault("webhook_urls", []string{})
	config.RegisterDefault("webhook_timeout", "5s")

	config.RegisterDefault("temporal_workflow_failure_panic", false)
	config.RegisterDefault("temporal_disable_registration_aliasing", false)
	config.RegisterDefault("temporal_sticky_workflow_cache_size", 40000)
	config.RegisterDefault("temporal_sticky_schedule_to_start_timeout", "5s")
	config.RegisterDefault("temporal_deadlock_detection_timeout", "2s")

	config.RegisterDefault("action_crons_enabled", false)

	// queue handler grace period: how long a finished handler stays alive before auto-terminating
	// short for local dev; prod overrides via config
	config.RegisterDefault("queue_handler_grace_period", "1m")

	// queue idle timeout: how long a queue workflow stays alive with no activity before terminating
	// short for local dev; prod overrides via config
	config.RegisterDefault("queue_idle_timeout", "10m")

	// queue continue-as-new hint period: how often the CAN listener checks for restart hints
	config.RegisterDefault("queue_continue_as_new_hint_period", "1m")

	// queue drain timeout: how long to wait for in-flight signals to complete before restarting/stopping
	config.RegisterDefault("queue_drain_timeout", "5m")

	// runner process uptime thresholds: how long before auto-shutdown
	// defaults are short for local dev; prod overrides via config
	config.RegisterDefault("process_install_uptime_threshold", "8h")
	config.RegisterDefault("process_mng_uptime_threshold", "168h")
	config.RegisterDefault("process_build_uptime_threshold", "8h")

	config.RegisterDefault("general_purge_stale_data_cron", "0 6 * * *")
	config.RegisterDefault("general_purge_stale_data_duration_ago", "168h")
	config.RegisterDefault("queue_signal_cleanup_enabled", true)

	// Slack auto-link: empty TeamID or empty OrgLabelKey disables the feature.
	config.RegisterDefault("slack_auto_link_team_id", "")
	config.RegisterDefault("slack_auto_link_channel_id", "")
	config.RegisterDefault("slack_auto_link_org_label_key", "")
	config.RegisterDefault("slack_auto_link_org_label_value", "")

	config.RegisterDefault("internal_email_domains", []string{})

	config.RegisterDefault("posthog_host", "https://us.i.posthog.com")

	// Nuon Auth Service Configs
	config.RegisterDefault("nuon_auth_session_key", "insecure-session-key-for-dev-giqi8x82Ti2+qTQ5ofpazomHkQPSnMY")
	config.RegisterDefault("nuon_auth_allow_all_users", false)
	config.RegisterDefault("disable_account_signup", false)
	config.RegisterDefault("disable_org_creation", false)
	config.RegisterDefault("disable_vcs_connection_callback", false)
	config.RegisterDefault("nuon_auth_session_ttl", 24*60)
	config.RegisterDefault("nuon_auth_token_ttl", 24*60)
	config.RegisterDefault("nuon_auth_allowed_domains", []string{}) // defaults to an empty list so the empty string doesn't raise errors
	config.RegisterDefault("nuon_auth_self_signup_org_id", "")
	config.RegisterDefault("nuon_auth_self_signup_domains", []string{})
	config.RegisterDefault("nuon_auth_self_signup_role", "")

	config.RegisterDefault("allowed_hosts_mode", "enforce")
	config.RegisterDefault("allowed_hosts_runner_api", []string{})
	config.RegisterDefault("allowed_hosts_public_api", []string{})
	config.RegisterDefault("allowed_hosts_runner_bootstrap", []string{})
	config.RegisterDefault("allowed_hosts_stack_templates", []string{})
	config.RegisterDefault("allowed_hosts_config_fetch", []string{})
	config.RegisterDefault("aws_marketplace_nested_template_url_prefixes", []string{DefaultAWSMarketplaceNestedTemplateURLPrefix})

	// OAuth 2.0 authorization server (used by MCP clients)
	config.RegisterDefault("oauth_dcr_enabled", true) // allow dynamic client registration (RFC 7591)
	config.RegisterDefault("oauth_dcr_redirect_hosts", []string{
		"claude.ai", "www.claude.ai", "claude.com",
		"cursor.com", "www.cursor.com",
		"vscode.dev", "insiders.vscode.dev",
	})
	config.RegisterDefault("oauth_access_token_ttl", 60)        // minutes
	config.RegisterDefault("oauth_refresh_token_ttl", 30*24*60) // minutes (30 days)

	// Blob storage configuration
	config.RegisterDefault("blob_storage_bucket", "nuon-dev")
	config.RegisterDefault("blob_storage_region", "us-west-2")

	// Flow check thresholds
	config.RegisterDefault("stale_plan_threshold", "72h") // override with STALE_PLAN_THRESHOLD env var

	// Opt out of workflow-type defaults for component and action roles across all
	// orgs with USE_LEGACY_MAINTENANCE_ROLE_DEFAULT=true. Overrides and sandbox
	// operation defaults are unaffected.
	config.RegisterDefault("use_legacy_maintenance_role_default", false)

	config.RegisterDefault("gcp_legacy_role_fallback", false)
	config.RegisterDefault("legacy_image_auth_enabled", true)

	config.RegisterDefault("cors_allow_all_origins", false)
	config.RegisterDefault("cors_allow_loopback_origins", false)

	config.RegisterDefault("control_plane_build_isolation", BuildIsolationInProcess)
	config.RegisterDefault("control_plane_build_cpu", "2")
	config.RegisterDefault("control_plane_build_memory", "4Gi")
	config.RegisterDefault("control_plane_build_ephemeral_storage", "20Gi")
}

const (
	BuildIsolationInProcess = "in-process"
	BuildIsolationPod       = "pod"
)

type Config struct {
	worker.Config `config:",squash"`

	// configs for starting and introspecting service
	GitRef                   string   `config:"git_ref" validate:"required"`
	Version                  string   `config:"version" validate:"required"`
	MetricsTags              []string `config:"metrics_tags"`
	DisableMetrics           bool     `config:"disable_metrics"`
	OTELExporterOTLPEndpoint string   `config:"otel_exporter_otlp_endpoint"`
	OTELExporterOTLPProtocol string   `config:"otel_exporter_otlp_protocol"`
	TelemetryInstallLabels   string   `config:"telemetry_install_labels"`

	StateTelemetryEnabled bool   `config:"state_telemetry_enabled"`
	StateTelemetryLevel   string `config:"state_telemetry_level"`

	ServiceName       string `config:"service_name" validate:"required"`
	ServiceType       string `config:"service_type" validate:"required"`
	ServiceDeployment string `config:"service_deployment"`

	RootDomain string `config:"root_domain"` // for all services

	HTTPPort               string `config:"http_port" validate:"required"`
	InternalHTTPPort       string `config:"internal_http_port" validate:"required"`
	RunnerHTTPPort         string `config:"runner_http_port" validate:"required"`
	StackHTTPPort          string `config:"stack_http_port" validate:"required"`
	AuthHTTPPort           string `config:"auth_http_port" validate:"required"`
	AdminDashboardHTTPPort string `config:"admin_dashboard_http_port" validate:"required"`
	AdminDashboardDistDir  string `config:"admin_dashboard_dist_dir"`
	SlackHTTPPort          string `config:"slack_http_port" validate:"required"`
	MCPHTTPPort            string `config:"mcp_http_port"`
	NuonctlMCPHTTPPort     string `config:"nuonctl_mcp_http_port"`

	WorkerHealthcheckPort    string `config:"worker_healthcheck_port"`
	WorkerHealthcheckEnabled bool   `config:"worker_healthcheck_enabled"`

	GracefulShutdownTimeout time.Duration `config:"graceful_shutdown_timeout" validate:"required"`

	// psql connection parameters
	DBName                       string `config:"db_name" validate:"required"`
	DBHost                       string `config:"db_host" validate:"required"`
	DBReplicaHost                string `config:"db_replica_host"`
	DBGormReplicaHost            string `config:"db_gorm_replica_host"`
	DBReplicaEnabled             bool   `config:"db_replica_enabled"`
	DBReplicaBypassOptIn         bool   `config:"db_replica_bypass_opt_in"`
	DBPort                       string `config:"db_port" validate:"required"`
	DBSSLMode                    string `config:"db_ssl_mode" validate:"required"`
	DBPassword                   string `config:"db_password"`
	DBUser                       string `config:"db_user" validate:"required"`
	DBZapLog                     bool   `config:"db_use_zap"`
	DBUseIAM                     bool   `config:"db_use_iam"`
	DBRegion                     string `config:"db_region" validate:"required"`
	CloudProvider                string `config:"cloud_provider"`
	DBLogQueries                 bool   `config:"db_log_queries"`
	DebugEnableQueryCollector    bool   `config:"debug_enable_query_collector"`
	QueryCollectorDisabledTables string `config:"query_collector_disabled_tables"`
	DBMaxConnections             int32  `config:"db_max_connections"`

	// clickhouse connection parameters
	ClickhouseDBName         string        `config:"clickhouse_db_name" validate:"required"`
	ClickhouseDBHost         string        `config:"clickhouse_db_host" validate:"required"`
	ClickhouseDBUser         string        `config:"clickhouse_db_user" validate:"required"`
	ClickhouseDBPassword     string        `config:"clickhouse_db_password" validate:"required"`
	ClickhouseDBPort         string        `config:"clickhouse_db_port" validate:"required"`
	ClickhouseDBUseTLS       bool          `config:"clickhouse_db_use_tls"`
	ClickhouseDBReadTimeout  time.Duration `config:"clickhouse_db_read_timeout" validate:"required"`
	ClickhouseDBWriteTimeout time.Duration `config:"clickhouse_db_write_timeout" validate:"required"`
	ClickhouseDBDialTimeout  time.Duration `config:"clickhouse_db_dial_timeout" validate:"required"`

	// kafka configuration. Two security protocols: PLAINTEXT locally, and SSL
	// with the client certificate Strimzi issues our KafkaUser in deployed
	// environments. KafkaEnabled gates whether producers use Kafka vs writing
	// straight to ClickHouse.
	KafkaEnabled          bool   `config:"kafka_enabled"`
	KafkaBrokers          string `config:"kafka_brokers"`
	KafkaSecurityProtocol string `config:"kafka_security_protocol"`
	KafkaTLSCAPath        string `config:"kafka_tls_ca_path"`
	KafkaTLSCertPath      string `config:"kafka_tls_cert_path"`
	KafkaTLSKeyPath       string `config:"kafka_tls_key_path"`
	KafkaClientID         string `config:"kafka_client_id"`
	// Bounds a synchronous produce, used by the log write paths. franz-go retries
	// a buffered record effectively forever, so this is what keeps a broker outage
	// from blocking a runner's log write rather than falling back to ClickHouse.
	KafkaProduceTimeout time.Duration `config:"kafka_produce_timeout"`
	// Each consumer derives its own group as <prefix>-<name>, so one consumer
	// restarting doesn't rebalance the others.
	KafkaConsumerGroupPrefix            string        `config:"kafka_consumer_group_prefix"`
	KafkaConsumerFetchMaxWait           time.Duration `config:"kafka_consumer_fetch_max_wait"`
	KafkaConsumerFetchMinBytes          int32         `config:"kafka_consumer_fetch_min_bytes"`
	KafkaConsumerFetchMaxBytes          int32         `config:"kafka_consumer_fetch_max_bytes"`
	KafkaConsumerFetchMaxPartitionBytes int32         `config:"kafka_consumer_fetch_max_partition_bytes"`
	KafkaConsumerMaxConcurrentFetches   int           `config:"kafka_consumer_max_concurrent_fetches"`
	// Liveness threshold for a stuck handler call — see the healthcheck server
	// in internal/health/consumer.go. Deliberately separate from any consumer's
	// own fetch tuning: it's a backstop against a hang, not a knob to tune.
	KafkaConsumerLivenessTimeout time.Duration `config:"kafka_consumer_liveness_timeout"`
	ConsumerHealthcheckPort      string        `config:"consumer_healthcheck_port"`

	// temporal configuration
	TemporalHost                          string        `config:"temporal_host"  validate:"required"`
	TemporalStickyWorkflowCacheSize       int           `config:"temporal_sticky_workflow_cache_size"`
	TemporalDataConverterLargePayloadSize int           `config:"temporal_dataconverter_large_payload_size"`
	LargePayloadType                      string        `config:"large_payload_type"`
	TemporalBlobS3Prefix                  string        `config:"temporal_blob_s3_prefix"`
	TemporalBlobCacheDir                  string        `config:"temporal_blob_cache_dir"`
	TemporalBlobCacheMaxCount             int           `config:"temporal_blob_cache_max_count"`
	TemporalBlobCacheMaxSizeMB            int           `config:"temporal_blob_cache_max_size_mb"`
	TemporalBlobS3Timeout                 time.Duration `config:"temporal_blob_s3_timeout"`
	TemporalWorkflowFailurePanic          bool          `config:"temporal_workflow_failure_panic"`
	TemporalDisableRegistrationAliasing   bool          `config:"temporal_disable_registration_aliasing"`
	TemporalStickyScheduleToStartTimeout  time.Duration `config:"temporal_sticky_schedule_to_start_timeout"`
	TemporalDeadlockDetectionTimeout      time.Duration `config:"temporal_deadlock_detection_timeout"`

	// github configuration
	GithubAppID            string `config:"github_app_id"`
	GithubAppKey           string `config:"github_app_key"`
	GithubAppKeySecretName string `config:"github_app_key_secret_name" validate:"required"`
	// OAuth client of the same GitHub App, used to confirm that the user who
	// finished an install actually owns the installation_id they report.
	GithubAppClientID     string `config:"github_app_client_id"`
	GithubAppClientSecret string `config:"github_app_client_secret"`

	// base urls for filling in various fields on objects
	SandboxArtifactsBaseURL string `config:"sandbox_artifacts_base_url" validate:"required"`

	// middleware configuration
	Middlewares               []string `config:"middlewares"`
	InternalMiddlewares       []string `config:"internal_middlewares"`
	RunnerMiddlewares         []string `config:"runner_middlewares"`
	StackMiddlewares          []string `config:"stack_middlewares"`
	AuthMiddlewares           []string `config:"auth_middlewares"`
	AdminDashboardMiddlewares []string `config:"admin_dashboard_middlewares"`
	SlackMiddlewares          []string `config:"slack_middlewares"`
	// Reflect any Origin and still send Allow-Credentials. Default false restricts Origin to app_url.
	CORSAllowAllOrigins bool `config:"cors_allow_all_origins"`
	// Also reflect plain-http loopback origins on any port. Default false.
	// service_deployment=local turns this on without the flag.
	CORSAllowLoopbackOrigins bool `config:"cors_allow_loopback_origins"`

	// Slack app configuration (Phase 0–4 of slackbot integration).
	// Tokens are stored plaintext in DB; these env-var-driven values back
	// OAuth + signed-webhook verification at the listener layer.
	SlackClientID         string `config:"slack_client_id"`
	SlackClientSecret     string `config:"slack_client_secret"`
	SlackSigningSecret    string `config:"slack_signing_secret"`
	SlackStateJWTSecret   string `config:"slack_state_jwt_secret"`
	SlackOAuthRedirectURL string `config:"slack_oauth_redirect_url"`

	// Nuon Auth Config
	NuonAuthSessionKey        string   `config:"nuon_auth_session_key"`
	NuonAuthSessionTTL        int      `config:"nuon_auth_session_ttl"`
	NuonAuthTokenTTL          int      `config:"nuon_auth_token_ttl"`
	NuonAuthAllowedDomains    []string `config:"nuon_auth_allowed_domains"` // domains from which emails can register
	NuonAuthAllowAllUsers     bool     `config:"nuon_auth_allow_all_users"` // if true, any user with an allowedDomain can sign in
	NuonAuthSelfSignupOrgID   string   `config:"nuon_auth_self_signup_org_id"`
	NuonAuthSelfSignupDomains []string `config:"nuon_auth_self_signup_domains"`
	NuonAuthSelfSignupRole    string   `config:"nuon_auth_self_signup_role"`

	DisableAccountSignup bool `config:"disable_account_signup"`
	DisableOrgCreation   bool `config:"disable_org_creation"`

	DisableVCSConnectionCallback bool `config:"disable_vcs_connection_callback"`
	// Skips the GitHub user-authorization check on the connection callback.
	// For local stacks and e2e runs without an OAuth client; never set in prod.
	DisableVCSConnectionOwnershipCheck bool `config:"disable_vcs_connection_ownership_check"`

	// OIDC workload identity federation
	OIDCFederationEnabled              bool `config:"oidc_federation_enabled"`                // enables the /v1/oidc token exchange and trust policy endpoints (default off)
	OIDCFederationAllowInsecureIssuers bool `config:"oidc_federation_allow_insecure_issuers"` // allow http:// issuer URLs in trust policies (local dev only)

	// When true, GET .../processes/:id/shutdowns is public so pre-auth runners
	// can still observe shutdown requests during upgrades.
	PublicRunnerProcessShutdowns bool `config:"public_runner_process_shutdowns"`

	AllowedHostsMode            string   `config:"allowed_hosts_mode" validate:"omitempty,oneof=warn enforce"`
	AllowedHostsRunnerAPI       []string `config:"allowed_hosts_runner_api"`
	AllowedHostsPublicAPI       []string `config:"allowed_hosts_public_api"`
	AllowedHostsRunnerBootstrap []string `config:"allowed_hosts_runner_bootstrap"`
	AllowedHostsStackTemplates  []string `config:"allowed_hosts_stack_templates"`
	AllowedHostsConfigFetch     []string `config:"allowed_hosts_config_fetch"`

	// Prefixes the Nuon VPC and runner nested templates of an AWS Marketplace stack must be
	// served from. Setting it replaces the default, so keep the default entry to still allow
	// the Nuon-published templates.
	AWSMarketplaceNestedTemplateURLPrefixes []string `config:"aws_marketplace_nested_template_url_prefixes"`

	URLPolicy *urlpolicy.Policy `config:"-" validate:"-"`

	// OAuth 2.0 authorization server (MCP clients)
	OAuthDCREnabled       bool     `config:"oauth_dcr_enabled"`
	OAuthDCRRedirectHosts []string `config:"oauth_dcr_redirect_hosts"`
	OAuthAccessTokenTTL   int      `config:"oauth_access_token_ttl"`  // minutes
	OAuthRefreshTokenTTL  int      `config:"oauth_refresh_token_ttl"` // minutes

	// Nuon Auth: Default Provider ConfigS
	NuonAuthProviderType string `config:"nuon_auth_provider_type"` // NOTE: becomes required after auth is in GA
	NuonAuthClientID     string `config:"nuon_auth_client_id"`
	NuonAuthClientSecret string `config:"nuon_auth_client_secret"`
	NuonAuthIssuerURL    string `config:"nuon_auth_issuer_url"`
	NuonAuthRedirectURL  string `config:"nuon_auth_redirect_url"`
	NuonAuthProviderName string `config:"nuon_auth_provider_name"` // label shown on the sign-in page
	NuonBrandedLogin     bool   `config:"nuon_branded_login"`

	PostHogKey  string `config:"posthog_key"`
	PostHogHost string `config:"posthog_host"`
	BYOCName    string `config:"nuon_byoc_name"`

	// links
	AppURL       string `config:"app_url" validate:"required"`
	RunnerAPIURL string `config:"runner_api_url" validate:"required"`
	StackAPIURL  string `config:"stack_api_url"`
	// AzureRunnerAuthAudience is the Nuon app audience (api://<client-id>) runners
	// should request instead of an ARM token. Empty leaves runner auth on the ARM
	// audience. When set, runner auth accepts both, and new Azure stacks request it.
	AzureRunnerAuthAudience string `config:"azure_runner_auth_audience"`
	PublicAPIURL            string `config:"public_api_url" validate:"required"`
	// MarketplacePublicURL serves AWS Marketplace callbacks when PublicAPIURL is not
	// reachable from the internet. Empty uses PublicAPIURL.
	MarketplacePublicURL string `config:"marketplace_public_url"`
	// OIDCIssuerURL is the issuer AWS and Azure fetch signing keys from. Cloud trust
	// policies pin it, so changing it breaks verified connections. Empty uses PublicAPIURL.
	OIDCIssuerURL string `config:"oidc_issuer_url"`
	AdminAPIURL   string `config:"admin_api_url" validate:"required"`
	TemporalUIURL string `config:"temporal_ui_url" validate:"required"`

	// flags for controlling the background workers
	ForceSandboxMode           bool          `config:"force_sandbox_mode"`
	ForceOnboardingSandboxMode bool          `config:"force_onboarding_sandbox_mode"`
	SandboxModeSleep           time.Duration `config:"sandbox_mode_sleep" validate:"required"`
	SandboxModeEnableRunners   bool          `config:"sandbox_mode_enable_runners"`
	EnableSupportUsers         bool          `config:"enable_support_users"`

	RunnerPlanRegistryCredentials bool `config:"runner_plan_registry_credentials"`

	// ControlPlaneBuildIsolation selects where control-plane builds that run
	// customer code execute: in-process or in an isolated Kubernetes pod.
	ControlPlaneBuildIsolation string `config:"control_plane_build_isolation" validate:"oneof=in-process pod"`
	ControlPlaneBuildImage     string `config:"control_plane_build_image"`
	// ControlPlaneBuildRunnerAPIURL is the runner API URL as the executor sees
	// it; empty uses RunnerAPIURL.
	ControlPlaneBuildRunnerAPIURL   string `config:"control_plane_build_runner_api_url"`
	ControlPlaneBuildNamespace      string `config:"control_plane_build_namespace"`
	ControlPlaneBuildServiceAccount string `config:"control_plane_build_service_account"`
	ControlPlaneBuildRuntimeClass   string `config:"control_plane_build_runtime_class"`
	// ControlPlaneBuildNodeSelector is a comma-separated key=value list.
	ControlPlaneBuildNodeSelector string `config:"control_plane_build_node_selector"`
	// ControlPlaneBuildTolerations is a comma-separated list of key[=value]:effect.
	ControlPlaneBuildTolerations      string `config:"control_plane_build_tolerations"`
	ControlPlaneBuildCPU              string `config:"control_plane_build_cpu"`
	ControlPlaneBuildMemory           string `config:"control_plane_build_memory"`
	ControlPlaneBuildEphemeralStorage string `config:"control_plane_build_ephemeral_storage"`

	// ForcedEnabledFeatures lists flags this deployment pins on for every org: they
	// resolve enabled regardless of the stored per-org value and cannot be toggled off.
	ForcedEnabledFeatures string `config:"forced_enabled_features"`
	// AutoEnabledFeatures lists flags stored true on newly created orgs. Unlike
	// ForcedEnabledFeatures, they can still be toggled off.
	AutoEnabledFeatures string `config:"auto_enabled_features"`

	// flags for controlling creation of integration users
	IntegrationGithubInstallID string `config:"integration_github_install_id" validate:"required"`

	// notifications configuration
	LoopsAPIKey string `config:"loops_api_key" validate:"required"`
	// Deprecated: legacy Slack webhook send path is gone; field is read only to populate unused NotificationsConfig rows pending a follow-up cleanup.
	InternalSlackWebhookURL string `config:"internal_slack_webhook_url"`
	DisableNotifications    bool   `config:"disable_notifications"`

	// webhook configuration
	WebhookURLs    []string      `config:"webhook_urls"`
	WebhookTimeout time.Duration `config:"webhook_timeout"`

	// Audit export requires its own endpoint; the generic OTLP endpoint does not
	// enable it. An empty endpoint leaves the audit emitter disabled.
	AuditOTLPEndpoint string `config:"audit_otlp_endpoint"`
	AuditOTLPToken    string `config:"audit_otlp_token"`

	TelemetryJWKS          string `config:"telemetry_jwks,secure"`
	TelemetryJWTIssuer     string `config:"telemetry_jwt_issuer"`
	TelemetryRelayEndpoint string `config:"telemetry_relay_endpoint"`

	// configuration for runners
	RunnerContainerImageURL      string `config:"runner_container_image_url" validate:"required"`
	RunnerContainerImageURLGCP   string `config:"runner_container_image_url_gcp"`
	RunnerContainerImageURLAzure string `config:"runner_container_image_url_azure"`
	RunnerContainerImageTag      string `config:"runner_container_image_tag" validate:"required"`
	UseLocalRunners              bool   `config:"use_local_runners"`

	// Runner VMs verify the runner image's keyless signature before running it: warn logs a failure,
	// enforce refuses to run an image that fails.
	RunnerContainerImageVerificationMode        string `config:"runner_container_image_verification_mode" validate:"omitempty,oneof=disabled warn enforce"`
	RunnerContainerImageSignatureIssuer         string `config:"runner_container_image_signature_issuer"`
	RunnerContainerImageSignatureIdentityRegexp string `config:"runner_container_image_signature_identity_regexp"`

	// AWS IID auth
	AWSIIDCertsDir string `config:"aws_iid_certs_dir"`

	// cloudformation phone home
	AWSCloudFormationStackTemplateBucketRegion string `config:"aws_cloudformation_stack_template_bucket_region"`
	AWSCloudFormationStackTemplateBucket       string `config:"aws_cloudformation_stack_template_bucket"`
	AWSCloudFormationStackTemplateBaseURL      string `config:"aws_cloudformation_stack_template_base_url"`
	AWSCloudFormationStackTemplateRoleARN      string `config:"aws_cloudformation_stack_template_role_arn"`
	RunnerEnableSupport                        bool   `config:"runner_enable_support"`
	RunnerDefaultSupportIAMRole                string `config:"runner_default_support_iam_role_arn"`

	// configuration for managing cloud infra for orgs, apps and installs
	ManagementAccountID string `config:"management_account_id" validate:"required"`

	// ManagementRegion is where management-account resources live. Distinct from
	// AppRegion: it is baked into customer-deployed artifacts (the phone-home
	// Lambda's NUON_PHONE_HOME_SECRET_REGION), so it must be stated explicitly
	// rather than inherited from the pod's AWS_REGION.
	ManagementRegion string `config:"management_region"`

	// AWS management (not required for GCP)
	ManagementIAMRoleARN     string `config:"management_iam_role_arn"`
	ManagementECRRegistryID  string `config:"management_ecr_registry_id"`
	ManagementECRRegistryARN string `config:"management_ecr_registry_arn"`

	// phone home auth (see plans/phone-home-auth-shared-secret.md)
	//
	// The phone-home secret always lives in AWS Secrets Manager in a Nuon-owned AWS
	// account, whichever cloud this control plane runs on, because the reader is the
	// customer's phone-home Lambda and Secrets Manager is the only store it can
	// reach. CloudProvider only selects the credential chain — see
	// ManagementSecretsCreds.
	//
	// AWSPhoneHomeCMKARN is the shared CMK encrypting the secret. It is required for
	// cross-account reads: the AWS-managed aws/secretsmanager key policy cannot be
	// edited and is scoped to kms:CallerAccount, so a customer principal fails
	// kms:Decrypt no matter how permissive the secret's resource policy is.
	AWSPhoneHomeCMKARN string `config:"aws_phone_home_cmk_arn"`
	// AWSPhoneHomeSecretsRoleARN is the role in the Nuon AWS account that owns the
	// secret. Set it on GCP-hosted control planes, where ManagementIAMRoleARN is
	// legitimately empty; on AWS it defaults to ManagementIAMRoleARN.
	AWSPhoneHomeSecretsRoleARN string `config:"aws_phone_home_secrets_role_arn"`
	// PhoneHomeScriptURL overrides the phone-home Lambda source for every app in this
	// environment, below a per-app AppRunnerConfig.PhoneHomeScriptURL and above the
	// pinned default. Exists so a dev or staging control plane can exercise an
	// unreleased script without moving the default that production shares.
	PhoneHomeScriptURL    string `config:"phone_home_script_url"`
	PhoneHomeAuthRequired bool   `config:"phone_home_auth_required"`

	// runner identity broker (see plans/runner-job-sts-identity.md)
	//
	// AWSRunnerIdentityBrokerRoleARN is the role in the Nuon orgs AWS account that
	// ctl-api assumes to manage the per-runner and per-job IAM roles under
	// /nuon/runners/ and /nuon/jobs/. Like the phone-home secrets role it is an AWS
	// role whichever cloud this control plane runs on. The orgs account ID is
	// derived from it, see RunnerIdentityAccountID.
	//
	// Empty is a supported state, not a misconfiguration. BYOC control planes get
	// their broker from a standalone module the operator applies in their own AWS
	// account (the byoc-ph-secrets precedent), and until they do, vendor-side
	// runner identity is simply off for that plane: see RunnerIdentityEnabled.
	// Nothing may fail, and no template parameter may change, because it is unset.
	AWSRunnerIdentityBrokerRoleARN string `config:"aws_runner_identity_broker_role_arn"`
	// AWSRunnerIdentityBoundaryPolicyARN is the permissions boundary every minted
	// role is created with; the broker's iam:CreateRole grant is conditioned on it,
	// so a CreateRole without it is refused. Set together with the broker ARN or
	// not at all (validateRunnerIdentityConfig).
	AWSRunnerIdentityBoundaryPolicyARN string `config:"aws_runner_identity_boundary_policy_arn"`

	// GCP management (not required for AWS)
	ManagementGARRepositoryURL string `config:"management_gar_repository_url"`

	// Azure management (not required for AWS/GCP)
	ManagementACRRegistryURL      string `config:"management_acr_registry_url"`
	ManagementAzureTenantID       string `config:"management_azure_tenant_id"`
	ManagementAzureClientID       string `config:"management_azure_client_id"`
	ManagementAzureSubscriptionID string `config:"management_azure_subscription_id"`
	ManagementAzureResourceGroup  string `config:"management_azure_resource_group"`
	ManagementAzureOIDCIssuerURL  string `config:"management_azure_oidc_issuer_url"`

	// configuration for apps
	AppRegion string `config:"app_region" validate:"required"`

	// configuration for managing the public dns zone
	DNSManagementIAMRoleARN string `config:"dns_management_iam_role_arn"` // AWS-only
	DNSZoneID               string `config:"dns_zone_id" validate:"required"`
	DNSRootDomain           string `config:"dns_root_domain" validate:"required"`

	// analytics configuration
	SegmentWriteKey  string `config:"segment_write_key" validate:"required"`
	DisableAnalytics bool   `config:"disable_analytics"`

	MaxRequestSize       int64         `config:"max_request_size" validate:"required"`
	RunnerMaxRequestSize int64         `config:"runner_max_request_size" validate:"required"`
	MaxRequestDuration   time.Duration `config:"max_request_duration" validate:"required"`

	// Force debug mode for everything
	ForceDebugMode              bool `config:"force_debug_mode"`
	LogRequestBody              bool `config:"log_request_body"`
	EnableHttpBinDebugEndpoints bool `config:"enable_httpbin_debug_endpoints"`
	EnableEndpointAuditing      bool `config:"enable_endpoint_auditing"`
	EvaluationJourneyEnabled    bool `config:"evaluation_journey_enabled"`

	// chaos configuration
	ChaosRate   int           `config:"chaos_rate"`
	ChaosErrors []string      `config:"chaos_errors"`
	ChaosRoutes []string      `config:"chaos_routes"`
	ChaosSleep  time.Duration `config:"chaos_sleep"`

	// Runner process uptime thresholds
	ProcessInstallUptimeThreshold time.Duration `config:"process_install_uptime_threshold"`
	ProcessMngUptimeThreshold     time.Duration `config:"process_mng_uptime_threshold"`

	// Queue handler grace period
	QueueHandlerGracePeriod time.Duration `config:"queue_handler_grace_period"`

	// Queue idle timeout: how long before an idle queue workflow terminates
	QueueIdleTimeout time.Duration `config:"queue_idle_timeout"`

	// Queue continue-as-new hint period: how often the CAN listener checks for restart hints
	QueueContinueAsNewHintPeriod time.Duration `config:"queue_continue_as_new_hint_period"`

	// Queue continue-as-new history max: trigger CAN when workflow history exceeds this length
	QueueContinueAsNewHistoryMax int `config:"queue_continue_as_new_history_max"`

	// Queue drain timeout: how long to wait for in-flight signals before restarting/stopping
	QueueDrainTimeout time.Duration `config:"queue_drain_timeout"`

	// Action crons
	ActionCronsEnabled bool `config:"action_crons_enabled"`

	// Deprecated: set min_cli_version_warn. Still read when that is empty, and still returned for older CLIs.
	MinCLIVersion string `config:"min_cli_version"`

	MinCLIVersionWarn  string `config:"min_cli_version_warn"`
	MinCLIVersionError string `config:"min_cli_version_error"`

	// below this the CLI syncs app configs client-side, which never sends action or
	// runbook ids, so those are silently dropped from installs
	ServerSideSyncMinCLIVersion string `config:"server_side_sync_min_cli_version"`

	GeneralPurgeStaleDataCron        string        `config:"general_purge_stale_data_cron"`
	GeneralPurgeStaleDataDurationAgo time.Duration `config:"general_purge_stale_data_duration_ago" validate:"required"`

	// When enabled (default), the daily cron hard-deletes process_healthcheck and healthcheck queue signals older than 7 days.
	QueueSignalCleanupEnabled bool `config:"queue_signal_cleanup_enabled"`

	// LogStreamAccountSweepMode controls the log stream service account sweep: "on" deletes idle accounts, "dry-run" only counts them, anything else (the default) is off.
	LogStreamAccountSweepMode string `config:"log_stream_account_sweep_mode"`

	// DeadTokenCleanupMode controls the hard delete of long-revoked and long-expired tokens: "on" deletes them, "dry-run" only counts them, anything else (the default) is off.
	DeadTokenCleanupMode string `config:"dead_token_cleanup_mode"`

	// BlobBackfillRatePerSecond caps how many S3 PUTs/sec the blob backfill activity issues. Defaults to 500 when unset.
	BlobBackfillRatePerSecond int `config:"blob_backfill_rate_per_second"`

	// BlobReadEnabled gates reading large fields from the S3 blob. When false
	// (default) reads fall back to the legacy column. Currently gates composite
	// plan reads.
	BlobReadEnabled bool `config:"blob_read_enabled"`

	// Slack auto-link reconciler. TeamID + OrgLabelKey must both be set;
	// ChannelID is optional and seeds a default org-wide subscription per link.
	SlackAutoLinkTeamID        string `config:"slack_auto_link_team_id"`
	SlackAutoLinkChannelID     string `config:"slack_auto_link_channel_id"`
	SlackAutoLinkOrgLabelKey   string `config:"slack_auto_link_org_label_key"`
	SlackAutoLinkOrgLabelValue string `config:"slack_auto_link_org_label_value"`

	// InternalEmailDomains: creator emails matching these skip the default
	// slack-auto-link label seeding in CreateOrg.
	InternalEmailDomains []string `config:"internal_email_domains"`

	// SFTrialEndpoint posts a Salesforce trial-signup record when a user creates
	// their first org. Empty disables the integration (e.g. BYOC/self-hosted).
	SFTrialEndpoint string `config:"sf_trial_access_endpoint"`

	// Blob storage configuration. Provider selects the backend: "s3" (default,
	// AWS-hosted installs) or "gcs" (self-hosted control-plane installs on GCP,
	// where BlobStorageBucket is a native GCS bucket rather than S3).
	BlobStorageBucket string `config:"blob_storage_bucket" validate:"required_unless=BlobStorageProvider filesystem"`
	BlobStorageRegion string `config:"blob_storage_region" validate:"required_unless=BlobStorageProvider filesystem"`

	AppBundleStorageProvider          string        `config:"app_bundle_storage_provider" validate:"omitempty,oneof=s3 gcs"`
	AppBundleStorageBucket            string        `config:"app_bundle_storage_bucket"`
	AppBundleStorageRegion            string        `config:"app_bundle_storage_region"`
	AppBundleStorageEndpoint          string        `config:"app_bundle_storage_endpoint"`
	AppBundleStorageForcePathStyle    bool          `config:"app_bundle_storage_force_path_style"`
	AppBundleStoragePrefix            string        `config:"app_bundle_storage_prefix"`
	AppBundleStorageGCSServiceAccount string        `config:"app_bundle_storage_gcs_service_account"`
	AppBundleGrantTTL                 time.Duration `config:"app_bundle_grant_ttl"`

	EmbeddedRegistryEnabled               bool          `config:"embedded_registry_enabled"`
	EmbeddedRegistryURL                   string        `config:"embedded_registry_url"`
	EmbeddedRegistryInternalURL           string        `config:"embedded_registry_internal_url"`
	EmbeddedRegistryTokenSecret           string        `config:"embedded_registry_token_secret"`
	EmbeddedRegistryHTTPPort              string        `config:"embedded_registry_http_port"`
	EmbeddedRegistryInternalHTTPPort      string        `config:"embedded_registry_internal_http_port"`
	EmbeddedRegistryDrainTimeout          time.Duration `config:"embedded_registry_drain_timeout"`
	EmbeddedRegistryStoragePath           string        `config:"embedded_registry_storage_path"`
	EmbeddedRegistryStorageBucket         string        `config:"embedded_registry_storage_bucket"`
	EmbeddedRegistryStorageRegion         string        `config:"embedded_registry_storage_region"`
	EmbeddedRegistryStorageEndpoint       string        `config:"embedded_registry_storage_endpoint"`
	EmbeddedRegistryStorageForcePathStyle bool          `config:"embedded_registry_storage_force_path_style"`

	BlobStorageProvider string `config:"blob_storage_provider" validate:"required,oneof=s3 gcs filesystem"`
	BlobStoragePath     string `config:"blob_storage_path" validate:"required_if=BlobStorageProvider filesystem"`

	// Enqueuer worker pool size — how many signals can be enqueued in parallel.
	EnqueuerMaxWorkers int `config:"enqueuer_max_workers"`

	// Heartbeater configuration — batched ClickHouse writes for runner heartbeats.
	HeartbeaterFlushInterval time.Duration `config:"heartbeater_flush_interval"`
	HeartbeaterBatchSize     int           `config:"heartbeater_batch_size"`

	// DisableEmitterSignals when true causes all emitter-originated signals to be
	// skipped (not emitted and not processed).
	DisableEmitterSignals bool `config:"disable_emitter_signals"`

	// Flow check thresholds
	StalePlanThreshold string `config:"stale_plan_threshold"`

	// UseLegacyMaintenanceRoleDefault keeps component and action defaults on
	// maintenance instead of deriving them from the parent workflow type.
	UseLegacyMaintenanceRoleDefault bool `config:"use_legacy_maintenance_role_default"`

	GCPLegacyRoleFallback bool `config:"gcp_legacy_role_fallback"`

	LegacyImageAuthEnabled bool `config:"legacy_image_auth_enabled"`
}

func (c *Config) EmbeddedRegistryHost() (host string, plainHTTP bool, err error) {
	return registryHost("embedded_registry_url", c.EmbeddedRegistryURL)
}

func (c *Config) EmbeddedRegistryInternalHost() (host string, plainHTTP bool, err error) {
	if c.EmbeddedRegistryInternalURL == "" {
		return c.EmbeddedRegistryHost()
	}
	return registryHost("embedded_registry_internal_url", c.EmbeddedRegistryInternalURL)
}

func (c *Config) ManagedRegistryDialHost() string {
	if !c.EmbeddedRegistryEnabled {
		return ""
	}
	host, plainHTTP, err := c.EmbeddedRegistryInternalHost()
	if err != nil || !plainHTTP {
		return ""
	}
	return host
}

func registryHost(name, rawURL string) (host string, plainHTTP bool, err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", false, fmt.Errorf("invalid %s: %w", name, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.Trim(u.Path, "/") != "" {
		return "", false, fmt.Errorf("%s must look like https://registry.example.com, got %q", name, rawURL)
	}
	return u.Host, u.Scheme == "http", nil
}

func (c *Config) IsAWS() bool {
	return c.CloudProvider != "gcp" && c.CloudProvider != "azure"
}

func (c *Config) IsGCP() bool {
	return c.CloudProvider == "gcp"
}

func (c *Config) IsAzure() bool {
	return c.CloudProvider == "azure"
}

func (c *Config) CFTemplateUploadCreds() *credentials.Config {
	if c.IsGCP() && c.AWSCloudFormationStackTemplateRoleARN != "" {
		return &credentials.Config{
			Region: c.AWSCloudFormationStackTemplateBucketRegion,
			AssumeRole: &credentials.AssumeRoleConfig{
				RoleARN:                c.AWSCloudFormationStackTemplateRoleARN,
				SessionName:            "ctl-api-install-templates",
				SessionDurationSeconds: 30 * 60,
				UseGCPOIDC:             true,
			},
		}
	}
	return &credentials.Config{
		Region:     c.AWSCloudFormationStackTemplateBucketRegion,
		UseDefault: true,
	}
}

// ManagementSecretsCreds returns credentials for the Nuon AWS account holding the
// phone-home secret, or nil when this control plane has no path to it.
//
// The secret is always in AWS; only the chain differs. An AWS-hosted control plane
// assumes the management role directly, the same one ECR management uses. A
// GCP-hosted one takes one extra step, exchanging the pod's GCP identity for the
// role via sts:AssumeRoleWithWebIdentity. Azure has no federation path to AWS —
// AssumeRoleConfig offers UseGithubOIDC and UseGCPOIDC only — so it returns nil and
// callers skip.
//
// Note this reports how *Nuon* authenticates, not what cloud the install is on.
// Gating phone-home auth on Config.IsAWS instead would silently disable it for every
// AWS install running under a GCP-hosted control plane.
func (c *Config) ManagementSecretsCreds() *credentials.Config {
	roleARN := c.AWSPhoneHomeSecretsRoleARN
	if roleARN == "" && c.IsAWS() {
		roleARN = c.ManagementIAMRoleARN
	}
	if roleARN == "" {
		return nil
	}

	return &credentials.Config{
		Region: c.ManagementRegion,
		AssumeRole: &credentials.AssumeRoleConfig{
			RoleARN:                roleARN,
			SessionName:            "ctl-api-phone-home-secrets",
			SessionDurationSeconds: 60 * 60,
			UseGCPOIDC:             c.IsGCP(),
		},
	}
}

// RunnerIdentityBrokerCreds returns credentials for the Nuon orgs AWS account where
// per-runner and per-job IAM roles live, or nil when vendor-side runner identity is
// not configured. Same credential chain as ManagementSecretsCreds: direct assume on
// AWS, web identity on GCP, no path on Azure.
func (c *Config) RunnerIdentityBrokerCreds() *credentials.Config {
	if c.AWSRunnerIdentityBrokerRoleARN == "" || c.IsAzure() {
		return nil
	}

	return &credentials.Config{
		Region: c.ManagementRegion,
		AssumeRole: &credentials.AssumeRoleConfig{
			RoleARN:                c.AWSRunnerIdentityBrokerRoleARN,
			SessionName:            "ctl-api-runner-identity",
			SessionDurationSeconds: 60 * 60,
			UseGCPOIDC:             c.IsGCP(),
		},
	}
}

// RunnerIdentityEnabled reports whether this control plane can mint vendor-side
// runner and job identity roles. False on every plane that has not been given a
// broker, which today is every BYOC plane; callers treat it as "feature off", never
// as an error, and runner groups on such a plane are not eligible for sts-vendor.
func (c *Config) RunnerIdentityEnabled() bool {
	return c.RunnerIdentityBrokerCreds() != nil
}

// RunnerIdentityAccountID is the AWS account that holds the runner identity roles,
// taken from the broker role ARN so the two cannot disagree. Empty when the broker
// is not configured.
func (c *Config) RunnerIdentityAccountID() string {
	parsed, err := arn.Parse(c.AWSRunnerIdentityBrokerRoleARN)
	if err != nil {
		return ""
	}
	return parsed.AccountID
}

// validateRunnerIdentityConfig accepts the broker/boundary pair fully unset
// (vendor-side runner identity off, the BYOC default) or fully set and
// self-consistent. A half-set or cross-account pair would otherwise only surface
// as an iam:CreateRole AccessDenied on the first runner create.
func validateRunnerIdentityConfig(cfg *Config) error {
	broker, boundary := cfg.AWSRunnerIdentityBrokerRoleARN, cfg.AWSRunnerIdentityBoundaryPolicyARN
	if broker == "" && boundary == "" {
		return nil
	}
	if broker == "" || boundary == "" {
		return fmt.Errorf("aws_runner_identity_broker_role_arn and aws_runner_identity_boundary_policy_arn must be set together")
	}

	brokerARN, err := arn.Parse(broker)
	if err != nil || brokerARN.Service != "iam" || !strings.HasPrefix(brokerARN.Resource, "role/") {
		return fmt.Errorf("aws_runner_identity_broker_role_arn is not an IAM role ARN")
	}
	boundaryARN, err := arn.Parse(boundary)
	if err != nil || boundaryARN.Service != "iam" || !strings.HasPrefix(boundaryARN.Resource, "policy/") {
		return fmt.Errorf("aws_runner_identity_boundary_policy_arn is not an IAM policy ARN")
	}
	if brokerARN.AccountID != boundaryARN.AccountID {
		return fmt.Errorf("aws_runner_identity_broker_role_arn (account %s) and aws_runner_identity_boundary_policy_arn (account %s) must be in the same account",
			brokerARN.AccountID, boundaryARN.AccountID)
	}

	return nil
}

const DefaultAWSMarketplaceNestedTemplateURLPrefix = "https://nuon-artifacts.s3.us-west-2.amazonaws.com/aws-cloudformation-templates/"

var (
	builtinRunnerBootstrapHosts = []string{
		"https://raw.githubusercontent.com/nuonco/runner/",
		"https://nuon-artifacts.s3.us-west-2.amazonaws.com/runner/",
	}
	builtinStackTemplateHosts = []string{
		"https://nuon-artifacts.s3.us-west-2.amazonaws.com/",
		"https://raw.githubusercontent.com/nuonco/",
	}
)

func newURLPolicy(cfg *Config) (*urlpolicy.Policy, error) {
	stackTemplates := append([]string{}, builtinStackTemplateHosts...)
	if origin := urlOrigin(cfg.SandboxArtifactsBaseURL); origin != "" {
		stackTemplates = append(stackTemplates, origin)
	}

	policy, err := urlpolicy.New(urlpolicy.Config{
		Mode:      urlpolicy.Mode(cfg.AllowedHostsMode),
		AllowHTTP: cfg.ServiceDeployment == "local",
		Categories: map[urlpolicy.Category]urlpolicy.CategoryConfig{
			urlpolicy.CategoryRunnerAPI: {
				Entries:  cfg.AllowedHostsRunnerAPI,
				Builtins: nonEmpty(urlOrigin(cfg.RunnerAPIURL)),
			},
			urlpolicy.CategoryPublicAPI: {
				Entries:  cfg.AllowedHostsPublicAPI,
				Builtins: nonEmpty(urlOrigin(cfg.PublicAPIURL)),
			},
			urlpolicy.CategoryRunnerBootstrap: {
				Entries:  cfg.AllowedHostsRunnerBootstrap,
				Builtins: builtinRunnerBootstrapHosts,
			},
			urlpolicy.CategoryStackTemplates: {
				Entries:  cfg.AllowedHostsStackTemplates,
				Builtins: stackTemplates,
			},
			urlpolicy.CategoryConfigFetch: {
				Entries: cfg.AllowedHostsConfigFetch,
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("invalid allowed hosts config: %w", err)
	}
	return policy, nil
}

// MarketplacePublicBaseURL is the base URL AWS Marketplace and its buyers call.
func (c *Config) MarketplacePublicBaseURL() string {
	if c == nil {
		return ""
	}
	return c.publicURLOr(c.MarketplacePublicURL)
}

// OIDCIssuerBaseURL is the issuer for clouds that fetch the signing keys themselves.
func (c *Config) OIDCIssuerBaseURL() string {
	if c == nil {
		return ""
	}
	return c.publicURLOr(c.OIDCIssuerURL)
}

func (c *Config) publicURLOr(override string) string {
	if base := strings.TrimSpace(override); base != "" {
		return strings.TrimRight(base, "/")
	}
	return strings.TrimRight(c.PublicAPIURL, "/")
}

// validatePublicOrigin rejects a path because both hosts serve the API's routes at the
// root, so AWS would fetch URLs that have no route.
func validatePublicOrigin(key, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("%s must be an https origin without a path, such as https://public.example.com", key)
	}
	return nil
}

func urlOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func nonEmpty(values ...string) []string {
	var out []string
	for _, value := range values {
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func NewConfig() (*Config, error) {
	var cfg Config
	if err := config.LoadInto(nil, &cfg); err != nil {
		return nil, fmt.Errorf("unable to load config: %w", err)
	}

	v := validator.New()
	if err := v.Struct(cfg); err != nil {
		return nil, fmt.Errorf("unable to validate config: %w", err)
	}
	if err := validateGitHubAppCredentials(&cfg); err != nil {
		return nil, err
	}

	if cfg.CORSAllowLoopbackOrigins && cfg.ServiceDeployment != "local" {
		return nil, fmt.Errorf("cors_allow_loopback_origins is only allowed when service_deployment=local")
	}

	orgfeatures.SetForced(cfg.ForcedEnabledFeatures)
	orgfeatures.SetAuto(cfg.AutoEnabledFeatures)

	if err := validateRunnerIdentityConfig(&cfg); err != nil {
		return nil, err
	}

	urlPolicy, err := newURLPolicy(&cfg)
	if err != nil {
		return nil, err
	}
	cfg.URLPolicy = urlPolicy

	if err := urlprefix.Validate(cfg.AWSMarketplaceNestedTemplateURLPrefixes); err != nil {
		return nil, fmt.Errorf("invalid aws_marketplace_nested_template_url_prefixes: %w", err)
	}

	if err := validateBuildIsolationConfig(&cfg); err != nil {
		return nil, err
	}

	if err := validatePublicOrigin("oidc_issuer_url", cfg.OIDCIssuerURL); err != nil {
		return nil, err
	}
	if err := validatePublicOrigin("marketplace_public_url", cfg.MarketplacePublicURL); err != nil {
		return nil, err
	}

	if cfg.EmbeddedRegistryEnabled {
		if _, _, err := cfg.EmbeddedRegistryHost(); err != nil {
			return nil, err
		}
		if _, _, err := cfg.EmbeddedRegistryInternalHost(); err != nil {
			return nil, err
		}
		if _, err := ociregistrytoken.New(cfg.EmbeddedRegistryTokenSecret); err != nil {
			return nil, err
		}
	}

	switch {
	case cfg.EmbeddedRegistryEnabled:
	case cfg.IsGCP():
		if cfg.ManagementGARRepositoryURL == "" {
			return nil, fmt.Errorf("management_gar_repository_url is required when cloud_provider=gcp")
		}
	case cfg.IsAzure():
		if cfg.ManagementACRRegistryURL == "" {
			return nil, fmt.Errorf("management_acr_registry_url is required when cloud_provider=azure")
		}
	default:
		if cfg.ManagementIAMRoleARN == "" {
			return nil, fmt.Errorf("management_iam_role_arn is required when cloud_provider=aws")
		}
		if cfg.ManagementECRRegistryID == "" {
			return nil, fmt.Errorf("management_ecr_registry_id is required when cloud_provider=aws")
		}
	}

	return &cfg, nil
}

func validateBuildIsolationConfig(cfg *Config) error {
	if cfg.ControlPlaneBuildIsolation == BuildIsolationPod {
		if cfg.ControlPlaneBuildImage == "" || cfg.ControlPlaneBuildNamespace == "" || cfg.ControlPlaneBuildServiceAccount == "" {
			return fmt.Errorf("control_plane_build_image, control_plane_build_namespace, and control_plane_build_service_account are required when control_plane_build_isolation=pod")
		}
	}
	return nil
}

func validateGitHubAppCredentials(cfg *Config) error {
	hasID := strings.TrimSpace(cfg.GithubAppID) != ""
	hasKey := strings.TrimSpace(cfg.GithubAppKey) != ""
	if hasID != hasKey {
		return fmt.Errorf("github_app_id and github_app_key must both be set, or both be empty")
	}
	return nil
}

func (c *Config) HasGitHubApp() bool {
	return strings.TrimSpace(c.GithubAppID) != "" && strings.TrimSpace(c.GithubAppKey) != ""
}

func (c *Config) BuildExecutorRunnerAPIURL() string {
	if c.ControlPlaneBuildRunnerAPIURL != "" {
		return c.ControlPlaneBuildRunnerAPIURL
	}
	return c.RunnerAPIURL
}

func (c *Config) AllowedLoginDomains() []string {
	var domains []string
	for _, raw := range c.NuonAuthAllowedDomains {
		if domain := strings.ToLower(strings.TrimSpace(raw)); domain != "" {
			domains = append(domains, domain)
		}
	}
	return domains
}

type SelfSignupConfig struct {
	OrgID   string
	Domains []string
	Role    roles.Key
}

func (s SelfSignupConfig) Enabled() bool {
	return s.OrgID != "" && len(s.Domains) > 0 && s.Role != ""
}

func (s SelfSignupConfig) AllowsEmail(email string) bool {
	local, domain, ok := strings.Cut(email, "@")
	return ok && local != "" && slices.Contains(s.Domains, strings.ToLower(domain))
}

func (c *Config) SelfSignupConfig() (SelfSignupConfig, error) {
	orgID := strings.TrimSpace(c.NuonAuthSelfSignupOrgID)

	var domains []string
	for _, raw := range c.NuonAuthSelfSignupDomains {
		domain := strings.ToLower(strings.TrimSpace(raw))
		if domain == "" {
			continue
		}
		if strings.ContainsAny(domain, "@ \t\r\n") || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
			return SelfSignupConfig{}, fmt.Errorf("invalid nuon_auth_self_signup_domains entry %q", raw)
		}
		if !slices.Contains(domains, domain) {
			domains = append(domains, domain)
		}
	}

	rawRole := strings.TrimSpace(c.NuonAuthSelfSignupRole)
	var roleKey roles.Key
	if rawRole != "" {
		parsed, err := roles.ParseSelfSignupKey(rawRole)
		if err != nil {
			return SelfSignupConfig{}, fmt.Errorf("invalid nuon_auth_self_signup_role: %w", err)
		}
		roleKey = parsed
	}

	if orgID == "" && len(domains) == 0 {
		return SelfSignupConfig{}, nil
	}
	if orgID == "" || len(domains) == 0 {
		return SelfSignupConfig{}, fmt.Errorf("nuon_auth_self_signup_org_id and nuon_auth_self_signup_domains must both be set")
	}
	if allowed := c.AllowedLoginDomains(); len(allowed) > 0 {
		for _, domain := range domains {
			if !slices.Contains(allowed, domain) {
				return SelfSignupConfig{}, fmt.Errorf("nuon_auth_self_signup_domains entry %q is not in nuon_auth_allowed_domains, so its users could never sign in", domain)
			}
		}
	}
	if roleKey == "" {
		roleKey = roles.OrgReader
	}

	return SelfSignupConfig{
		OrgID:   orgID,
		Domains: domains,
		Role:    roleKey,
	}, nil
}
