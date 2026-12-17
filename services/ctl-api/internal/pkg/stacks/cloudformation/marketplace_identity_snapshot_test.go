package cloudformation

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	pkgappbundle "github.com/nuonco/nuon/pkg/appbundle"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
)

const (
	snapshotInstallSentinel   = "mpinstall0000000000000000a"
	snapshotRunnerSentinel    = "mprunner00000000000000000a"
	snapshotPhoneHomeSentinel = "mpphonehome00000000000000a"
)

func compileFullMarketplaceTemplate(t *testing.T) map[string]any {
	t.Helper()
	runner := strings.Replace(mockRunnerASGTemplateYAML, "Resources:", "  RunnerEnvVars:\n    Type: String\n    Default: \"\"\nResources:", 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/vpc.yaml" {
			_, _ = w.Write([]byte(mockVPCTemplateYAML))
			return
		}
		_, _ = w.Write([]byte(runner))
	}))
	defer server.Close()

	domain := pkgappbundle.InputPlaceholder("root_domain")
	inp := &stacks.TemplateInput{
		Install: &app.Install{ID: snapshotInstallSentinel, AppID: "app123", OrgID: "org123"},
		CloudFormationStackVersion: &app.InstallStackVersion{
			InstallID:    snapshotInstallSentinel,
			PhoneHomeID:  snapshotPhoneHomeSentinel,
			PhoneHomeURL: "https://api.example.com/v1/installs/" + snapshotInstallSentinel + "/phone-home/" + snapshotPhoneHomeSentinel,
		},
		AppCfg: &app.AppConfig{
			StackConfig: app.AppStackConfig{
				VPCNestedTemplateURL:    server.URL + "/vpc.yaml",
				RunnerNestedTemplateURL: server.URL + "/runner.yaml",
			},
			PermissionsConfig: app.AppPermissionsConfig{Roles: []app.AppAWSIAMRoleConfig{{
				Type:                         app.AWSIAMRoleTypeRunnerProvision,
				Name:                         snapshotInstallSentinel + "-provision",
				CloudFormationStackName:      "RunnerProvisionRole",
				CloudFormationStackParamName: "EnableRunnerProvision",
				Policies: []app.AppAWSIAMPolicyConfig{{
					Name:                    "provision",
					CloudFormationStackName: "RunnerProvisionPolicy",
					Contents:                []byte(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`),
				}},
			}}},
		},
		Runner:             &app.Runner{ID: snapshotRunnerSentinel},
		Settings:           &app.RunnerGroupSettings{RunnerAPIURL: "https://runner.example.com"},
		PhonehomeScript:    "import json\nimport os\ndef lambda_handler(event, context):\n    props = event\n    url = props[\"url\"]\n",
		RunnerEnvVars:      "export NUON_RUNNER_ID=" + snapshotRunnerSentinel + "\nexport ROOT_DOMAIN=" + domain,
		BundleCompile:      true,
		MarketplaceCompile: true,
	}
	tmpl, _, err := (&Templates{cfg: &internal.Config{}}).Template(inp)
	require.NoError(t, err)
	raw, err := tmpl.JSON()
	require.NoError(t, err)

	out, err := ToMarketplaceTemplate(raw, []MarketplaceIdentity{
		{Sentinel: snapshotInstallSentinel, SecretKey: installIDSecretKey},
		{Sentinel: snapshotRunnerSentinel, SecretKey: runnerIDSecretKey},
		{Sentinel: snapshotPhoneHomeSentinel, SecretKey: "phone_home_id"},
		{Sentinel: domain, SecretKey: MarketplaceInputSecretKey("root_domain")},
	}, nil)
	require.NoError(t, err)

	var doc map[string]any
	require.NoError(t, json.Unmarshal(out, &doc))
	return doc
}

func encodedContains(t *testing.T, v any, needle string) bool {
	t.Helper()
	encoded, err := json.Marshal(v)
	require.NoError(t, err)
	return strings.Contains(string(encoded), needle)
}

func referencesSharedSecret(t *testing.T, v any) bool {
	return encodedContains(t, v, `{"Ref":"`+MarketplaceSecretParam+`"}`) || encodedContains(t, v, "${"+MarketplaceSecretParam+"}")
}

var dynamicSecretRefPattern = regexp.MustCompile(`\{\{resolve:secretsmanager:([^:]+):SecretString:([^}]+)\}\}`)

// resolveSnapshot renders a Fn::Sub whose variables are identity references the way
// CloudFormation would against a stack copy holding values.
func resolveSnapshot(t *testing.T, v any, values map[string]string) string {
	t.Helper()
	if s, ok := v.(string); ok {
		return s
	}
	sub, ok := v.(map[string]any)["Fn::Sub"].([]any)
	require.True(t, ok, "expected Fn::Sub with variables, got %v", v)
	body := sub[0].(string)
	for name, ref := range sub[1].(map[string]any) {
		inner := ref.(map[string]any)["Fn::Sub"].(string)
		match := dynamicSecretRefPattern.FindStringSubmatch(inner)
		require.NotNil(t, match, inner)
		require.Equal(t, "${IdentitySnapshot.SecretArn}", match[1])
		body = strings.ReplaceAll(body, "${"+name+"}", values[match[2]])
	}
	return body
}

func TestMarketplaceTemplateNeverResolvesSharedSecretOutsideCreate(t *testing.T) {
	doc := compileFullMarketplaceTemplate(t)
	resources := doc["Resources"].(map[string]any)

	createTimeReaders := map[string]bool{
		setupGuardFunctionID: true, setupGuardRoleID: true,
		identitySnapshotFunctionID: true, identitySnapshotRoleID: true,
	}
	for _, logicalID := range sortedKeys(resources) {
		if !createTimeReaders[logicalID] {
			require.False(t, referencesSharedSecret(t, resources[logicalID]), "%s references %s", logicalID, MarketplaceSecretParam)
		}
	}
	for _, section := range []string{"Outputs", "Conditions", "Metadata", "Rules", "Mappings"} {
		require.False(t, referencesSharedSecret(t, doc[section]), "%s references %s", section, MarketplaceSecretParam)
	}

	encoded, err := json.Marshal(doc)
	require.NoError(t, err)
	refs := dynamicSecretRefPattern.FindAllStringSubmatch(string(encoded), -1)
	require.NotEmpty(t, refs)
	keys := map[string]bool{}
	for _, ref := range refs {
		require.Equal(t, "${IdentitySnapshot.SecretArn}", ref[1], ref[0])
		keys[ref[2]] = true
	}
	require.Equal(t, map[string]bool{"install_id": true, "runner_id": true, "phone_home_id": true, "input_root_domain": true}, keys)
}

func TestMarketplaceTemplateKeepsResolvedNames(t *testing.T) {
	doc := compileFullMarketplaceTemplate(t)
	resources := doc["Resources"].(map[string]any)
	props := func(id string) map[string]any {
		return resources[id].(map[string]any)["Properties"].(map[string]any)
	}

	const install, runner, phoneHome = "inlabc123def456ghi789jkl0", "runabc123def456ghi789jkl0", "phmabc123def456ghi789jkl0"
	values := map[string]string{"install_id": install, "runner_id": runner, "phone_home_id": phoneHome, "input_root_domain": "app.example.com"}

	require.Equal(t, "runner-"+runner, resolveSnapshot(t, props("RunnerCloudWatchLogGroup")["LogGroupName"], values))
	require.NotContains(t, resources, "RunnerCloudWatchLogStream")
	require.Equal(t, install+"-phone-home", resolveSnapshot(t, props("RunnerPhoneHomeRole")["RoleName"], values))
	require.Equal(t, install+"-provision", resolveSnapshot(t, props("RunnerProvisionRole")["RoleName"], values))
	require.Equal(t, "nuon/"+install+"/telemetry-export-config", resolveSnapshot(t, props("TelemetryExportSecret")["Name"], values))

	asg := props("RunnerAutoScalingGroup")["Parameters"].(map[string]any)
	require.Equal(t, install, resolveSnapshot(t, asg["InstallId"], values))
	require.Equal(t, runner, resolveSnapshot(t, asg["RunnerId"], values))
	require.Equal(t, "export NUON_RUNNER_ID="+runner+"\nexport ROOT_DOMAIN=app.example.com", resolveSnapshot(t, asg["RunnerEnvVars"], values))

	env := props("RunnerPhoneHome")["Environment"].(map[string]any)["Variables"].(map[string]any)
	require.Equal(t, "https://api.example.com/v1/installs/"+install+"/phone-home/"+phoneHome, resolveSnapshot(t, env[phoneHomeURLEnvVar], values))

	got, err := NestedStackIdentityParameters(mustJSON(t, doc))
	require.NoError(t, err)
	require.Equal(t, []string{"InstallId", "RunnerId"}, got["RunnerAutoScalingGroup"])
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func TestMarketplaceDeleteTimeReadersUseStackCopy(t *testing.T) {
	doc := compileFullMarketplaceTemplate(t)
	resources := doc["Resources"].(map[string]any)
	rsrc := func(id string) map[string]any { return resources[id].(map[string]any) }
	envOf := func(id string) map[string]any {
		return rsrc(id)["Properties"].(map[string]any)["Environment"].(map[string]any)["Variables"].(map[string]any)
	}
	stackCopy := map[string]any{"Fn::GetAtt": []any{identitySnapshotID, identitySnapshotSecretAttr}}

	require.Equal(t, stackCopy, envOf("RunnerPhoneHome")["NUON_PHONE_HOME_SECRET_ARN"])
	require.Equal(t, map[string]any{"Ref": "AWS::Region"}, envOf("RunnerPhoneHome")["NUON_PHONE_HOME_SECRET_REGION"])
	require.Equal(t, stackCopy, envOf(deprovisionFunctionID)["NUON_SECRET_ARN"])
	require.Equal(t, map[string]any{"Ref": "AWS::Region"}, envOf(deprovisionFunctionID)["NUON_SECRET_REGION"])
	for _, role := range []string{"RunnerPhoneHomeRole", deprovisionRoleID} {
		require.True(t, encodedContains(t, rsrc(role)["Properties"], `"Resource":{"Fn::GetAtt":["IdentitySnapshot","SecretArn"]}`), role)
	}

	snapshot := rsrc(identitySnapshotID)
	require.Equal(t, "Custom::StackIdentity", snapshot["Type"])
	require.Equal(t, []any{setupGuardID}, snapshot["DependsOn"])
	require.Equal(t, map[string]any{"ServiceToken": map[string]any{"Fn::GetAtt": []any{identitySnapshotFunctionID, "Arn"}}}, snapshot["Properties"])
	require.Contains(t, rsrc(deprovisionID)["DependsOn"], identitySnapshotID)

	for _, id := range []string{identitySnapshotFunctionID, identitySnapshotRoleID} {
		require.False(t, encodedContains(t, rsrc(id), identitySnapshotID+`"`), "%s must not depend on the snapshot it creates", id)
	}
	require.NotContains(t, rsrc(identitySnapshotRoleID)["Properties"], "PermissionsBoundary")

	fnName := rsrc(identitySnapshotFunctionID)["Properties"].(map[string]any)["FunctionName"].(map[string]any)["Fn::Sub"].([]any)[0].(string)
	require.Equal(t, "nuon-setup-guard-${StackGuid}-identity", fnName)
	require.LessOrEqual(t, len(strings.ReplaceAll(fnName, "${StackGuid}", "0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0")), 64)
	require.Less(t, len(identitySnapshotCode), lambdaInlineCodeLimit)
	require.LessOrEqual(t, countUniqueDynamicReferences(doc), maxDynamicReferences)
}

const snapshotHarness = `import json, os, sys, types

calls = []
captured = {}
cfn = types.ModuleType("cfnresponse")
cfn.SUCCESS = "SUCCESS"
cfn.FAILED = "FAILED"
def send(event, context, status, data, physical_id=None, noEcho=False, reason=None):
    captured.update(status=status, data=data, physical_id=physical_id, reason=reason or "")
cfn.send = send
sys.modules["cfnresponse"] = cfn

class ClientError(Exception):
    def __init__(self, code):
        super().__init__(code)
        self.response = {"Error": {"Code": code}}
class ResourceExistsException(Exception):
    pass
class ResourceNotFoundException(Exception):
    pass

class FakeSM:
    exceptions = types.SimpleNamespace(ResourceExistsException=ResourceExistsException, ResourceNotFoundException=ResourceNotFoundException)
    def get_secret_value(self, SecretId):
        calls.append(["get_secret_value", SecretId])
        return {"SecretString": os.environ["FAKE_SECRET_STRING"]}
    def create_secret(self, Name, SecretString, Description, Tags):
        calls.append(["create_secret", Name, SecretString])
        if os.environ.get("FAKE_EXISTS") == "1":
            raise ResourceExistsException()
        return {"ARN": "arn:aws:secretsmanager:us-east-1:123456789012:secret:" + Name + "-AbCdEf"}
    def describe_secret(self, SecretId):
        calls.append(["describe_secret", SecretId])
        return {"ARN": "arn:aws:secretsmanager:us-east-1:123456789012:secret:" + SecretId + "-AbCdEf"}
    def put_secret_value(self, SecretId, SecretString):
        calls.append(["put_secret_value", SecretId, SecretString])
        if os.environ.get("FAKE_PUT_FAILS") == "1":
            raise RuntimeError("throttled")
    def delete_secret(self, SecretId, ForceDeleteWithoutRecovery):
        calls.append(["delete_secret", SecretId, ForceDeleteWithoutRecovery])
        if os.environ.get("FAKE_NOT_FOUND") == "1":
            raise ResourceNotFoundException()

class FakeCFN:
    def describe_stack_resource(self, StackName, LogicalResourceId):
        calls.append(["describe_stack_resource", StackName, LogicalResourceId])
        owner = os.environ.get("FAKE_OWNER", "")
        if not owner:
            raise ClientError("ValidationError")
        return {"StackResourceDetail": {"PhysicalResourceId": owner}}

boto3 = types.ModuleType("boto3")
def client(svc, region_name=None):
    if os.environ.get("FAKE_NO_AWS") == "1":
        raise RuntimeError("no AWS call expected")
    return FakeCFN() if svc == "cloudformation" else FakeSM()
boto3.client = client
sys.modules["boto3"] = boto3

import code_under_test
event = json.loads(os.environ["EVENT"])
getattr(code_under_test, os.environ.get("ENTRY", "handler"))(event, None)
print(json.dumps({"captured": captured, "calls": calls}))
`

type snapshotRun struct {
	Captured struct {
		Status     string         `json:"status"`
		Data       map[string]any `json:"data"`
		PhysicalID string         `json:"physical_id"`
		Reason     string         `json:"reason"`
	} `json:"captured"`
	Calls [][]any `json:"calls"`
}

func runLambdaCode(t *testing.T, code string, event map[string]any, env ...string) snapshotRun {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "code_under_test.py"), []byte(code), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run.py"), []byte(snapshotHarness), 0o600))
	cmd := exec.Command("python3", filepath.Join(dir, "run.py"))
	cmd.Env = append(os.Environ(),
		"PYTHONPATH="+dir,
		"EVENT="+string(mustJSON(t, event)),
		"AWS_REGION=us-east-1",
		"NUON_SECRET_ARN="+sharedSecretARN,
		"NUON_SECRET_REGION=us-east-1",
	)
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	var res snapshotRun
	require.NoError(t, json.Unmarshal(out, &res), string(out))
	return res
}

const (
	sharedSecretARN = "arn:aws:secretsmanager:us-east-1:123456789012:secret:marketplace-deployment!prod-0a/NuonInstallSecretArn-0b-XyZaBc"
	snapshotStackID = "arn:aws:cloudformation:us-east-1:123456789012:stack/acme-prod/0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0"
	snapshotCopyARN = "arn:aws:secretsmanager:us-east-1:123456789012:secret:nuon/inlabc123/stack-identity-0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0-AbCdEf"
)

func calledWith(run snapshotRun, op string) [][]any {
	var out [][]any
	for _, c := range run.Calls {
		if c[0] == op {
			out = append(out, c)
		}
	}
	return out
}

func TestIdentitySnapshotRuntime(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	secret := `{"install_id":"inlabc123","runner_id":"runabc123","phone_home_id":"phm1","region":"us-east-1","phone_home_token":"tok","input_root_domain":"app.example.com"}`
	event := func(reqType, physical string) map[string]any {
		e := map[string]any{"RequestType": reqType, "StackId": snapshotStackID}
		if physical != "" {
			e["PhysicalResourceId"] = physical
		}
		return e
	}

	t.Run("create copies the shared secret into a stack-owned secret", func(t *testing.T) {
		run := runLambdaCode(t, identitySnapshotCode, event("Create", ""), "FAKE_SECRET_STRING="+secret)
		require.Equal(t, "SUCCESS", run.Captured.Status, run.Captured.Reason)
		require.Equal(t, snapshotCopyARN, run.Captured.PhysicalID)
		require.Equal(t, map[string]any{"SecretArn": snapshotCopyARN}, run.Captured.Data)
		require.Equal(t, [][]any{{"get_secret_value", sharedSecretARN}}, calledWith(run, "get_secret_value"))
		require.Equal(t, [][]any{{"create_secret", "nuon/inlabc123/stack-identity-0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0", secret}}, calledWith(run, "create_secret"))
	})

	t.Run("create retried after the copy exists rewrites it", func(t *testing.T) {
		run := runLambdaCode(t, identitySnapshotCode, event("Create", ""), "FAKE_SECRET_STRING="+secret, "FAKE_EXISTS=1")
		require.Equal(t, "SUCCESS", run.Captured.Status, run.Captured.Reason)
		require.Equal(t, snapshotCopyARN, run.Captured.PhysicalID)
		require.Equal(t, [][]any{{"put_secret_value", snapshotCopyARN, secret}}, calledWith(run, "put_secret_value"))
	})

	t.Run("a create that fails after the copy exists lets delete remove it", func(t *testing.T) {
		copyName := "nuon/inlabc123/stack-identity-0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0"
		run := runLambdaCode(t, identitySnapshotCode, event("Create", ""), "FAKE_SECRET_STRING="+secret, "FAKE_EXISTS=1", "FAKE_PUT_FAILS=1")
		require.Equal(t, "FAILED", run.Captured.Status)
		require.Equal(t, copyName, run.Captured.PhysicalID)

		run = runLambdaCode(t, identitySnapshotCode, event("Delete", copyName))
		require.Equal(t, "SUCCESS", run.Captured.Status, run.Captured.Reason)
		require.Equal(t, [][]any{{"delete_secret", copyName, true}}, run.Calls)

		run = runLambdaCode(t, identitySnapshotCode, event("Update", copyName), "FAKE_NO_AWS=1")
		require.Equal(t, "FAILED", run.Captured.Status)

		for _, physical := range []string{
			"nuon/inlabc123/stack-identity-11111111-2222-3333-4444-555555555555",
			"nuon/inlabc123/stack-identity-0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0-x",
			"nuon/../stack-identity-0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0",
		} {
			run = runLambdaCode(t, identitySnapshotCode, event("Delete", physical), "FAKE_NO_AWS=1")
			require.Equal(t, "SUCCESS", run.Captured.Status, physical)
			require.Empty(t, run.Calls, physical)
		}
	})

	t.Run("create on an existing stack keeps its install", func(t *testing.T) {
		run := runLambdaCode(t, identitySnapshotCode, event("Create", ""), "FAKE_SECRET_STRING="+secret, "FAKE_OWNER=inlabc123-phone-home")
		require.Equal(t, "SUCCESS", run.Captured.Status, run.Captured.Reason)

		run = runLambdaCode(t, identitySnapshotCode, event("Create", ""), "FAKE_SECRET_STRING="+secret, "FAKE_OWNER=inlother99-phone-home")
		require.Equal(t, "FAILED", run.Captured.Status)
		require.Contains(t, run.Captured.Reason, "now belong to install inlabc123")
		require.Empty(t, calledWith(run, "create_secret"))
	})

	t.Run("create without an install ID fails", func(t *testing.T) {
		run := runLambdaCode(t, identitySnapshotCode, event("Create", ""), `FAKE_SECRET_STRING={"pending":true}`)
		require.Equal(t, "FAILED", run.Captured.Status)
		require.Contains(t, run.Captured.Reason, "no install ID")
		require.Empty(t, calledWith(run, "create_secret"))
		require.NotContains(t, run.Captured.Reason, "tok")
	})

	t.Run("update returns the stored copy without AWS calls", func(t *testing.T) {
		run := runLambdaCode(t, identitySnapshotCode, event("Update", snapshotCopyARN), "FAKE_NO_AWS=1")
		require.Equal(t, "SUCCESS", run.Captured.Status, run.Captured.Reason)
		require.Equal(t, snapshotCopyARN, run.Captured.PhysicalID)
		require.Equal(t, map[string]any{"SecretArn": snapshotCopyARN}, run.Captured.Data)
		require.Empty(t, run.Calls)

		run = runLambdaCode(t, identitySnapshotCode, event("Update", "stack-identity"), "FAKE_NO_AWS=1")
		require.Equal(t, "FAILED", run.Captured.Status)
	})

	t.Run("delete removes only this stack's copy and never reads the shared secret", func(t *testing.T) {
		run := runLambdaCode(t, identitySnapshotCode, event("Delete", snapshotCopyARN), "FAKE_SECRET_STRING="+secret)
		require.Equal(t, "SUCCESS", run.Captured.Status, run.Captured.Reason)
		require.Equal(t, [][]any{{"delete_secret", snapshotCopyARN, true}}, run.Calls)

		run = runLambdaCode(t, identitySnapshotCode, event("Delete", snapshotCopyARN), "FAKE_SECRET_STRING="+secret, "FAKE_NOT_FOUND=1")
		require.Equal(t, "SUCCESS", run.Captured.Status, run.Captured.Reason)

		other := strings.Replace(snapshotCopyARN, "0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0", "11111111-2222-3333-4444-555555555555", 1)
		for _, physical := range []string{"stack-identity", other, sharedSecretARN} {
			run = runLambdaCode(t, identitySnapshotCode, event("Delete", physical), "FAKE_NO_AWS=1")
			require.Equal(t, "SUCCESS", run.Captured.Status, physical)
			require.Empty(t, run.Calls, physical)
		}
	})

	t.Run("setup guard reads the shared secret only on create", func(t *testing.T) {
		for _, reqType := range []string{"Update", "Delete"} {
			run := runLambdaCode(t, setupGuardCode, event(reqType, "setup-guard"), "FAKE_NO_AWS=1")
			require.Equal(t, "SUCCESS", run.Captured.Status, reqType)
			require.Empty(t, run.Calls, reqType)
		}
	})
}

func TestAddIdentitySnapshotUsesInstallTagKey(t *testing.T) {
	resources := map[string]any{}
	require.NoError(t, addIdentitySnapshot(resources, "install.example.com/id"))
	fn := resources[identitySnapshotFunctionID].(map[string]any)
	code := fn["Properties"].(map[string]any)["Code"].(map[string]any)["ZipFile"].(string)
	require.Contains(t, code, `"Key": "install.example.com/id"`)
	require.NotContains(t, code, "install.nuon.co/id")
	require.NotContains(t, code, "__INSTALL_TAG_KEY__")
}
