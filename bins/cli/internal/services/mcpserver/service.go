package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/bins/cli/internal/services/version"
	"github.com/nuonco/nuon/pkg/agentclient"
)

const proxyCommand = "nuon agents mcp"

type Service struct {
	cfg         *config.Config
	allowWrites bool
	endpoint    string
	name        string
	progress    progressRelay
	auth        *authRoundTripper
}

// progressRelay forwards upstream progress notifications to the stdio client
// that started the tool call. Keyed by the progress token on that call.
type progressRelay struct {
	mu       sync.Mutex
	handlers map[string]func(context.Context, *mcp.ProgressNotificationParams)
}

func (r *progressRelay) listen(token any, fn func(context.Context, *mcp.ProgressNotificationParams)) func() {
	if token == nil {
		return func() {}
	}
	key := fmt.Sprint(token)
	r.mu.Lock()
	if r.handlers == nil {
		r.handlers = map[string]func(context.Context, *mcp.ProgressNotificationParams){}
	}
	r.handlers[key] = fn
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.handlers, key)
		r.mu.Unlock()
	}
}

func (r *progressRelay) forward(ctx context.Context, req *mcp.ProgressNotificationClientRequest) {
	if req == nil || req.Params == nil || req.Params.ProgressToken == nil {
		return
	}
	r.mu.Lock()
	fn := r.handlers[fmt.Sprint(req.Params.ProgressToken)]
	r.mu.Unlock()
	if fn != nil {
		fn(ctx, req.Params)
	}
}

type Option func(*Service)

func WithEndpoint(endpoint string) Option {
	return func(s *Service) {
		s.endpoint = endpoint
	}
}

func WithName(name string) Option {
	return func(s *Service) {
		s.name = name
	}
}

func New(cfg *config.Config, allowWrites bool, opts ...Option) *Service {
	svc := &Service{cfg: cfg, allowWrites: allowWrites}
	for _, opt := range opts {
		opt(svc)
	}
	return svc
}

func (s *Service) Run(ctx context.Context) error {
	upstream, err := s.connectUpstream(ctx)
	if err != nil {
		return fmt.Errorf("connecting to upstream MCP: %w", err)
	}
	defer upstream.Close()

	server, err := s.buildProxyServer(ctx, upstream)
	if err != nil {
		return fmt.Errorf("building proxy server: %w", err)
	}

	return server.Run(ctx, &mcp.StdioTransport{})
}

func (s *Service) mcpEndpoint() (string, error) {
	if s.endpoint != "" {
		return s.endpoint, nil
	}
	return EndpointFromAPIURL(s.cfg.APIURL)
}

func EndpointFromAPIURL(apiURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(apiURL, "/"))
	if err != nil || parsed.Hostname() == "" {
		return "", fmt.Errorf("unable to derive MCP URL from API URL %q; pass --url", apiURL)
	}

	if IsLocalAPIURL(apiURL) {
		return "http://localhost:8088/mcp", nil
	}

	// api.<host> is the public API. app.<host> is the dashboard, which proxies
	// /v1, so login accepts it as api_url (for example https://app.nuon.co).
	// Replacing that first label maps both onto mcp.<host>.
	prefix, ok := mcpHostPrefix(parsed.Hostname())
	if !ok {
		return "", fmt.Errorf("unable to derive MCP URL from API URL %q: hostname must start with api. or app.; pass --url", apiURL)
	}

	parsed.Host = strings.Replace(parsed.Host, prefix, "mcp.", 1)
	parsed.Path = "/mcp"
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func IsLocalAPIURL(apiURL string) bool {
	parsed, err := url.Parse(strings.TrimRight(apiURL, "/"))
	if err != nil {
		return false
	}

	switch parsed.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

func mcpHostPrefix(host string) (string, bool) {
	switch {
	case strings.HasPrefix(host, "api."):
		return "api.", true
	case strings.HasPrefix(host, "app."):
		return "app.", true
	default:
		return "", false
	}
}

func NameFromAPIURL(apiURL string) string {
	switch strings.TrimRight(apiURL, "/") {
	case "https://api.nuon.co", "https://app.nuon.co":
		return "nuon"
	case "https://api.stage.nuon.co", "https://app.stage.nuon.co":
		return "nuon-stage"
	default:
		return "nuon-local"
	}
}

func (s *Service) serverName() string {
	if s.name != "" {
		return s.name
	}
	return NameFromAPIURL(s.cfg.APIURL)
}

func (s *Service) connectUpstream(ctx context.Context) (*mcp.ClientSession, error) {
	endpoint, err := s.mcpEndpoint()
	if err != nil {
		return nil, err
	}

	auth := &authRoundTripper{
		token: s.cfg.APIToken,
		orgID: s.cfg.OrgID,
		base:  http.DefaultTransport,
	}
	s.auth = auth
	transport := &mcp.StreamableClientTransport{
		Endpoint: endpoint,
		HTTPClient: &http.Client{
			Transport: auth,
		},
	}

	client := mcp.NewClient(&mcp.Implementation{
		Name:    "nuon-cli-proxy",
		Version: version.Version,
	}, &mcp.ClientOptions{
		ProgressNotificationHandler: s.progress.forward,
	})

	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, err
	}

	return session, nil
}

func (s *Service) buildProxyServer(ctx context.Context, upstream *mcp.ClientSession) (*mcp.Server, error) {
	res, err := upstream.ListTools(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("listing upstream tools: %w", err)
	}

	// Carry upstream's Instructions (e.g. the skills pointer) onto the local
	// proxy server — it's only sent to clients on initialize, so it doesn't
	// show up in ListTools/ListResources and must be forwarded explicitly.
	var instructions string
	if init := upstream.InitializeResult(); init != nil {
		instructions = init.Instructions
	}
	instructions = appendCLIInstructions(instructions, CLIBinary(), CLIConfigFlag(s.cfg), s.cfg.OrgID, s.cfg.APIURL)

	server := mcp.NewServer(&mcp.Implementation{
		Name:    s.serverName(),
		Version: version.Version,
	}, &mcp.ServerOptions{
		Instructions: instructions,
		InitializedHandler: func(_ context.Context, req *mcp.InitializedRequest) {
			if req == nil {
				return
			}
			s.noteClient(req.ClientInfo())
		},
	})

	for _, tool := range res.Tools {
		if !s.allowWrites && isWriteTool(tool) {
			continue
		}

		toolCopy := *tool
		toolCopy.InputSchema = addOrgIDArgument(tool.InputSchema)
		mcp.AddTool(server, &toolCopy, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			if req != nil {
				s.noteClient(req.ClientInfo())
			}
			params := &mcp.CallToolParams{
				Name:      req.Params.Name,
				Arguments: req.Params.Arguments,
			}
			if token := req.Params.GetProgressToken(); token != nil {
				// JSON numbers decode as float64, which SetProgressToken panics on.
				if f, ok := token.(float64); ok {
					token = int64(f)
				}
				params.SetProgressToken(token)
				defer s.progress.listen(token, func(ctx context.Context, p *mcp.ProgressNotificationParams) {
					_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
						ProgressToken: token,
						Message:       p.Message,
						Progress:      p.Progress,
						Total:         p.Total,
					})
				})()
			}
			result, err := upstream.CallTool(ctx, params)
			if err != nil {
				return nil, nil, err
			}
			return result, nil, nil
		})
	}

	if err := s.proxyResources(ctx, upstream, server); err != nil {
		return nil, fmt.Errorf("listing upstream resources: %w", err)
	}

	return server, nil
}

// proxyResources mirrors upstream's resources and resource templates (e.g.
// agent skills) onto the local server, forwarding reads back upstream.
// Resources are read-only content, so they're never subject to the
// --allow-writes filter applied to tools.
func (s *Service) proxyResources(ctx context.Context, upstream *mcp.ClientSession, server *mcp.Server) error {
	resources, err := upstream.ListResources(ctx, nil)
	if err != nil {
		return err
	}
	for _, resource := range resources.Resources {
		resourceCopy := *resource
		server.AddResource(&resourceCopy, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			if req != nil {
				s.noteClient(req.ClientInfo())
			}
			return upstream.ReadResource(ctx, &mcp.ReadResourceParams{URI: req.Params.URI})
		})
	}

	templates, err := upstream.ListResourceTemplates(ctx, nil)
	if err != nil {
		return err
	}
	for _, tmpl := range templates.ResourceTemplates {
		tmplCopy := *tmpl
		server.AddResourceTemplate(&tmplCopy, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			if req != nil {
				s.noteClient(req.ClientInfo())
			}
			return upstream.ReadResource(ctx, &mcp.ReadResourceParams{URI: req.Params.URI})
		})
	}

	return nil
}

func isWriteTool(tool *mcp.Tool) bool {
	return strings.HasPrefix(tool.Description, "WRITE OPERATION:")
}

// CLIBinary is the command name used to start this process, such as nuon or nuon-dev.
func CLIBinary() string {
	return cliBinary(os.Args)
}

func cliBinary(args []string) string {
	if len(args) == 0 {
		return "nuon"
	}
	base := filepath.Base(args[0])
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "nuon"
	}
	return base
}

// CLIConfigFlag is the -C value this process was started with. Empty when
// the MCP server or CLI command was not given -C.
func CLIConfigFlag(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	return cfg.ConfigFlag
}

// CLICommandInstructions tells an agent which Nuon binary to use for local CLI
// work this MCP server asks for, and how to reach the HTTP API when neither MCP
// nor the CLI has a command. It includes -C only when that flag was passed.
// apiURL is the configured API host; the OpenAPI schema is {apiURL}/oapi/v3.
func CLICommandInstructions(binary, configFlag, apiURL string) string {
	name := commandName(binary)
	cmd := name
	intro := fmt.Sprintf("When you run a local Nuon CLI command on behalf of this MCP server, use the %s binary that started it. Do not apply that binary to Nuon CLI commands for other work.", name)
	if configFlag != "" {
		quoted := strconv.Quote(configFlag)
		cmd = name + " -C " + quoted
		intro = fmt.Sprintf("When you run a local Nuon CLI command on behalf of this MCP server, use %s and pass -C %s, matching how this server was started. Do not apply that binary or -C to Nuon CLI commands for other work.", name, quoted)
	}
	return fmt.Sprintf(
		"%s Validate an app config directory with `%s apps validate` from that directory, or pass the directory as the argument. Do not upload config files to validate them. When no MCP tool covers the operation, use that same CLI. When the CLI has no command for it, use `%s api --raw` if that command is already available. Do not install the api extension. Call the HTTP API with curl only as a last resort. %s",
		intro, cmd, cmd, OpenAPISchemaInstructions(apiURL),
	)
}

// OpenAPISchemaURL is the public HTTP API spec for apiURL.
// Empty when apiURL is unset.
func OpenAPISchemaURL(apiURL string) string {
	base := strings.TrimRight(strings.TrimSpace(apiURL), "/")
	if base == "" || base == "(unset)" {
		return ""
	}
	return base + "/oapi/v3"
}

// OpenAPISchemaInstructions tells an agent to read the public HTTP API schema
// at {api host}/oapi/v3 before guessing a docs path.
func OpenAPISchemaInstructions(apiURL string) string {
	loc := "{api host}/oapi/v3"
	if url := OpenAPISchemaURL(apiURL); url != "" {
		loc = url
	}
	return "When you need the HTTP API calls you can make, fetch the OpenAPI schema at " + loc + "."
}

func commandName(binary string) string {
	if binary == "" {
		return "nuon"
	}
	if strings.ContainsAny(binary, " \t\"'\\") {
		return strconv.Quote(binary)
	}
	return binary
}

func appendCLIInstructions(upstream, binary, configFlag, orgID, apiURL string) string {
	parts := []string{CLICommandInstructions(binary, configFlag, apiURL), orgSessionInstructions(orgID)}
	if upstream = withoutUpstreamOpenAPISchema(upstream); upstream != "" {
		parts = append([]string{upstream}, parts...)
	}
	return strings.Join(parts, " ")
}

// withoutUpstreamOpenAPISchema drops a control-plane schema sentence. That
// sentence is built from PublicAPIURL, which is the phone-home host and is not
// the API this CLI is configured to call. The proxy states {APIURL}/oapi/v3.
func withoutUpstreamOpenAPISchema(instructions string) string {
	const prefix = "When you need the HTTP API calls you can make, fetch the OpenAPI schema at "
	changed := false
	for {
		start := strings.Index(instructions, prefix)
		if start < 0 {
			break
		}
		changed = true
		rest := instructions[start+len(prefix):]
		end := strings.Index(rest, ".")
		if end < 0 {
			instructions = instructions[:start]
			break
		}
		instructions = instructions[:start] + rest[end+1:]
	}
	if !changed {
		return strings.TrimSpace(instructions)
	}
	return strings.Join(strings.Fields(instructions), " ")
}

func orgSessionInstructions(orgID string) string {
	selected := "(none selected)"
	if strings.TrimSpace(orgID) != "" {
		selected = orgID
	}
	return fmt.Sprintf(
		"The CLI config org is %s. Before the first org-scoped Nuon tool call, tell the user that org and ask whether this session should use it or a different org, then wait. When the CLI config org is (none selected), ask which org this session should use. Do not print the full org list. If the user names an org, resolve it with list_orgs and query. If they want to browse, show one page and say when has_more is true. Do not keep paging unless they ask for everything. After they answer, pass that x_nuon_org_id on every later org-scoped call in this conversation, including when it matches the config org. The proxy sends x_nuon_org_id as X-Nuon-Org-ID for that request only and does not store it. Do not write the choice back to the CLI config. whoami and list_orgs work without an org.",
		selected,
	)
}

const orgIDArgument = "x_nuon_org_id"

func addOrgIDArgument(schema any) any {
	property := map[string]any{
		"type":        "string",
		"description": "Organization for this call. The proxy sends it as X-Nuon-Org-ID and does not forward it. Omit to use the CLI config org.",
	}
	if schema == nil {
		return map[string]any{
			"type": "object",
			"properties": map[string]any{
				orgIDArgument: property,
			},
		}
	}

	encoded, err := json.Marshal(schema)
	if err != nil {
		return schema
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded == nil {
		return schema
	}
	properties, _ := decoded["properties"].(map[string]any)
	if properties == nil {
		properties = map[string]any{}
	}
	properties[orgIDArgument] = property
	decoded["properties"] = properties
	if _, ok := decoded["type"]; !ok {
		decoded["type"] = "object"
	}
	return decoded
}

// stripToolCallOrgID removes arguments.x_nuon_org_id from a tools/call JSON-RPC body
// and returns that value. Other messages are left unchanged.
func stripToolCallOrgID(body []byte) ([]byte, string, bool) {
	var msg map[string]json.RawMessage
	if err := json.Unmarshal(body, &msg); err != nil {
		return body, "", false
	}
	methodRaw, ok := msg["method"]
	if !ok {
		return body, "", false
	}
	var method string
	if err := json.Unmarshal(methodRaw, &method); err != nil || method != "tools/call" {
		return body, "", false
	}
	paramsRaw, ok := msg["params"]
	if !ok {
		return body, "", false
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal(paramsRaw, &params); err != nil {
		return body, "", false
	}
	argsRaw, ok := params["arguments"]
	if !ok || string(argsRaw) == "null" {
		return body, "", false
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(argsRaw, &args); err != nil {
		return body, "", false
	}
	orgRaw, ok := args[orgIDArgument]
	if !ok {
		return body, "", false
	}
	var orgID string
	if err := json.Unmarshal(orgRaw, &orgID); err != nil {
		return body, "", false
	}
	delete(args, orgIDArgument)

	rewrittenArgs, err := json.Marshal(args)
	if err != nil {
		return body, "", false
	}
	params["arguments"] = rewrittenArgs
	rewrittenParams, err := json.Marshal(params)
	if err != nil {
		return body, "", false
	}
	msg["params"] = rewrittenParams
	rewritten, err := json.Marshal(msg)
	if err != nil {
		return body, "", false
	}
	return rewritten, orgID, true
}

// noteClient fills attribution from the stdio client's clientInfo.name.
// Environment detection still sets cfg.Agent for ordinary CLI commands; the
// proxy does not use it. NUON_AGENT_CLIENT=off disables this.
func (s *Service) noteClient(info *mcp.Implementation) {
	if s == nil || s.auth == nil || info == nil {
		return
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv(agentclient.EnvVar)), "off") {
		return
	}
	name := sanitizeClientField(info.Name)
	if name != "" {
		s.auth.setAgent(name, agentclient.UserAgent(version.Version, name), proxyCommand)
	}
	s.auth.setMCPClient(name, sanitizeClientField(info.Version))
}

// sanitizeClientField trims v and returns "" when it is empty or contains a
// CR or LF, since those would make the upstream HTTP request invalid.
func sanitizeClientField(v string) string {
	v = strings.TrimSpace(v)
	if strings.ContainsAny(v, "\r\n") {
		return ""
	}
	return v
}

type authRoundTripper struct {
	token string
	orgID string
	base  http.RoundTripper

	mu               sync.Mutex
	agent            string
	userAgent        string
	command          string
	mcpClientName    string
	mcpClientVersion string
}

// setMCPClient records the MCP client name and version. Each field keeps the
// first non-empty value it receives.
func (a *authRoundTripper) setMCPClient(name, version string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mcpClientName == "" {
		a.mcpClientName = name
	}
	if a.mcpClientVersion == "" {
		a.mcpClientVersion = version
	}
}

func (a *authRoundTripper) setAgent(agent, userAgent, command string) {
	if a == nil || agent == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.agent != "" {
		return
	}
	a.agent = agent
	a.userAgent = userAgent
	a.command = command
}

func (a *authRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	orgID := a.orgID
	if req.Body != nil {
		body, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		if rewritten, callOrg, ok := stripToolCallOrgID(body); ok {
			body = rewritten
			if callOrg != "" {
				orgID = callOrg
			}
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		}
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	if orgID != "" {
		req.Header.Set("X-Nuon-Org-ID", orgID)
	}
	a.mu.Lock()
	agent, userAgent, command := a.agent, a.userAgent, a.command
	mcpName, mcpVersion := a.mcpClientName, a.mcpClientVersion
	a.mu.Unlock()
	if mcpName != "" {
		req.Header.Set(agentclient.MCPClientNameHeader, mcpName)
	}
	if mcpVersion != "" {
		req.Header.Set(agentclient.MCPClientVersionHeader, mcpVersion)
	}
	if agent != "" {
		req.Header.Set(agentclient.Header, agent)
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	if command != "" {
		req.Header.Set(agentclient.CommandHeader, command)
	}
	return a.base.RoundTrip(req)
}
