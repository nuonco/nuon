package cloudformation

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
)

const (
	deprovisionParam     = "EnableRunnerDeprovision"
	deprovisionRoleLogID = "RunnerDeprovision"
)

func deprovisionRoleInput(marketplace bool, enabledInStack *bool) *stacks.TemplateInput {
	deprovision := app.AppAWSIAMRoleConfig{
		Type:                         app.AWSIAMRoleTypeRunnerDeprovision,
		Name:                         marketplaceInstallIDSentinelForTest + "-deprovision",
		Description:                  "Deprovision role",
		CloudFormationStackName:      deprovisionRoleLogID,
		CloudFormationStackParamName: deprovisionParam,
	}
	if enabledInStack != nil {
		deprovision.EnabledInStack.Valid = true
		deprovision.EnabledInStack.Bool = *enabledInStack
	}
	provision := app.AppAWSIAMRoleConfig{
		Type:                         app.AWSIAMRoleTypeRunnerProvision,
		Name:                         marketplaceInstallIDSentinelForTest + "-provision",
		CloudFormationStackName:      "RunnerProvision",
		CloudFormationStackParamName: "EnableRunnerProvision",
	}

	inp := &stacks.TemplateInput{
		Install:            &app.Install{ID: marketplaceInstallIDSentinelForTest},
		AppCfg:             &app.AppConfig{},
		Runner:             &app.Runner{ID: "run123"},
		Settings:           &app.RunnerGroupSettings{},
		MarketplaceCompile: marketplace,
	}
	inp.AppCfg.PermissionsConfig.Roles = []app.AppAWSIAMRoleConfig{provision, deprovision}
	return inp
}

const marketplaceInstallIDSentinelForTest = "mpinstall0000000000000000a"

func TestGetRolesParameters_DeprovisionRoleRequiredInMarketplace(t *testing.T) {
	tpl := &Templates{cfg: &internal.Config{}}
	disabled := false

	t.Run("marketplace pins the parameter to true", func(t *testing.T) {
		for name, enabledInStack := range map[string]*bool{"unset": nil, "disabled in config": &disabled} {
			t.Run(name, func(t *testing.T) {
				params := tpl.getRolesParameters(deprovisionRoleInput(true, enabledInStack))

				p := params[deprovisionParam]
				assert.Equal(t, "true", p.Default)
				assert.Equal(t, []any{"true"}, p.AllowedValues)
			})
		}
	})

	t.Run("marketplace leaves the other roles toggleable", func(t *testing.T) {
		params := tpl.getRolesParameters(deprovisionRoleInput(true, nil))

		assert.Equal(t, []any{"true", "false"}, params["EnableRunnerProvision"].AllowedValues)
	})

	t.Run("regular stacks keep the toggle", func(t *testing.T) {
		params := tpl.getRolesParameters(deprovisionRoleInput(false, nil))
		assert.Equal(t, true, params[deprovisionParam].Default)
		assert.Equal(t, []any{"true", "false"}, params[deprovisionParam].AllowedValues)

		params = tpl.getRolesParameters(deprovisionRoleInput(false, &disabled))
		assert.Equal(t, false, params[deprovisionParam].Default)
		assert.Equal(t, []any{"true", "false"}, params[deprovisionParam].AllowedValues)
	})
}

func compileDeprovisionStack(t *testing.T, marketplace bool, enabledInStack *bool) map[string]any {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/yaml")
		_, _ = w.Write([]byte(mockVPCTemplateYAML))
	}))
	t.Cleanup(server.Close)

	inp := deprovisionRoleInput(marketplace, enabledInStack)
	inp.CloudFormationStackVersion = &app.InstallStackVersion{
		PhoneHomeURL: "https://api.example.com/v1/installs/" + marketplaceInstallIDSentinelForTest + "/phone-home/phm0000000000000000000000a",
	}
	inp.AppCfg.StackConfig = app.AppStackConfig{
		VPCNestedTemplateURL:    server.URL + "/vpc.yaml",
		RunnerNestedTemplateURL: server.URL + "/runner.yaml",
	}
	inp.PhonehomeScript = "print('phone home')"

	tmpl, err := (&Templates{cfg: &internal.Config{}}).getAWSTemplate(inp)
	require.NoError(t, err)
	raw, err := tmpl.JSON()
	require.NoError(t, err)

	if marketplace {
		raw, err = ToMarketplaceTemplate(raw, []MarketplaceIdentity{
			{Sentinel: marketplaceInstallIDSentinelForTest, SecretKey: "install_id"},
		}, nil)
		require.NoError(t, err)
	}

	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	return doc
}

func TestMarketplaceTemplate_DeprovisionRoleCannotBeDisabled(t *testing.T) {
	disabled := false
	doc := compileDeprovisionStack(t, true, &disabled)

	param := doc["Parameters"].(map[string]any)[deprovisionParam].(map[string]any)
	assert.Equal(t, "true", param["Default"])
	assert.Equal(t, []any{"true"}, param["AllowedValues"])

	cond := doc["Conditions"].(map[string]any)[deprovisionParam]
	assert.Equal(t, map[string]any{"Fn::Equals": []any{map[string]any{"Ref": deprovisionParam}, "true"}}, cond)

	resources := doc["Resources"].(map[string]any)
	role, ok := resources[deprovisionRoleLogID].(map[string]any)
	require.True(t, ok, "deprovision role resource must be in the template")
	assert.Equal(t, "AWS::IAM::Role", role["Type"])
	assert.Equal(t, deprovisionParam, role["Condition"])

	phoneHome := resources["PhoneHomeProps"].(map[string]any)["Properties"].(map[string]any)
	assert.Equal(t,
		map[string]any{"Fn::If": []any{deprovisionParam, map[string]any{"Fn::GetAtt": []any{deprovisionRoleLogID, "Arn"}}, ""}},
		phoneHome["deprovision_iam_role_arn"],
	)

}

func TestMarketplaceTemplate_DeprovisionCustomResourceWaitsOnTheRole(t *testing.T) {
	doc := compileDeprovisionStack(t, true, nil)
	resources := doc["Resources"].(map[string]any)

	deprovision := resources[deprovisionID].(map[string]any)
	assert.Equal(t, "Custom::Deprovision", deprovision["Type"])

	props := deprovision["Properties"].(map[string]any)
	outlives, _ := json.Marshal(props["Outlives"])
	assert.Contains(t, string(outlives), deprovisionRoleLogID)
}

func TestRegularTemplate_DeprovisionRoleKeepsToggle(t *testing.T) {
	disabled := false
	doc := compileDeprovisionStack(t, false, &disabled)

	param := doc["Parameters"].(map[string]any)[deprovisionParam].(map[string]any)
	assert.Equal(t, false, param["Default"])
	assert.Equal(t, []any{"true", "false"}, param["AllowedValues"])
	assert.NotContains(t, doc["Resources"], deprovisionID)
}

func TestDeprovisionCodeReportsFailuresToCloudFormation(t *testing.T) {
	assert.Contains(t, deprovisionCode, `cfnresponse.FAILED`)
	assert.Contains(t, deprovisionCode, `Nuon deprovision request failed: %s`)
	assert.Less(t, len(deprovisionCode), lambdaInlineCodeLimit)
}

func TestAddDeprovisionWiring(t *testing.T) {
	resources := map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(marketplaceInstallIDSentinelForTest),
		"Bucket":            map[string]any{"Type": "AWS::S3::Bucket"},
		"Role":              map[string]any{"Type": "AWS::IAM::Role", "Condition": deprovisionParam},
	}
	require.NoError(t, addDeprovision(resources))
	deprovisionFirst(resources)

	deprovision := resources[deprovisionID].(map[string]any)
	assert.Contains(t, deprovision["DependsOn"], "Bucket")
	assert.NotContains(t, deprovision["DependsOn"], "Role", "a conditional resource cannot be named in DependsOn")
	assert.Equal(t,
		[]any{map[string]any{"Fn::If": []any{deprovisionParam, map[string]any{"Ref": "Role"}, map[string]any{"Ref": "AWS::NoValue"}}}},
		deprovision["Properties"].(map[string]any)["Outlives"],
	)

	previous := deprovisionID
	for n := 1; n <= deprovisionExtraWaits; n++ {
		wait := resources[deprovisionWaitID(n)].(map[string]any)
		assert.Equal(t, []any{previous}, wait["DependsOn"])
		assert.Equal(t, "continue", wait["Properties"].(map[string]any)["OnTimeout"])
		assert.NotContains(t, deprovision["DependsOn"], deprovisionWaitID(n))
		previous = deprovisionWaitID(n)
	}
	assert.NotContains(t, deprovision["Properties"], "OnTimeout", "the last wait must fail on timeout")

	fn := resources[deprovisionFunctionID].(map[string]any)["Properties"].(map[string]any)
	vars := fn["Environment"].(map[string]any)["Variables"].(map[string]any)
	assert.Equal(t,
		"https://api.example.com/v1/installs/"+marketplaceInstallIDSentinelForTest+"/phone-home/phm0000000000000000000000a/deprovision",
		vars["NUON_DEPROVISION_URL"],
	)

	assert.Error(t, addDeprovision(resources), "a second call must not overwrite the resources")
}

func TestDeprovisionRuntimeCases(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "deprov.py"), []byte(deprovisionCode), 0o600))
	harness := `import json, sys, types

case = json.loads(sys.argv[1])
out = {"bodies": [], "invokes": 0}
now = [0.0]

cfn = types.ModuleType("cfnresponse")
cfn.SUCCESS, cfn.FAILED = "SUCCESS", "FAILED"
def send(event, context, status, data, physical_id, reason=""):
    out["status"], out["reason"], out["elapsed"] = status, reason, now[0]
cfn.send = send
sys.modules["cfnresponse"] = cfn

class Client:
    def get_secret_value(self, SecretId):
        return {"SecretString": json.dumps({"phone_home_token": "tok"})}
    def invoke(self, FunctionName, InvocationType, Payload):
        out["invokes"] += 1
        out["next"] = json.loads(Payload)
boto3 = types.ModuleType("boto3")
boto3.client = lambda svc, region_name=None: Client()
sys.modules["boto3"] = boto3

class Resp:
    def __init__(self, status, data):
        self.status, self.data = status, data
class Pool:
    def request(self, method, url, body, headers, timeout):
        out["bodies"].append(json.loads(body))
        n = len(out["bodies"])
        if case.get("fail_all") or (case.get("fail_even") and n % 2 == 0):
            return Resp(500, b"boom")
        done = case.get("finish_at") and n >= case["finish_at"]
        status = case.get("final", "success") if done else "in-progress"
        return Resp(200, json.dumps({"workflow_id": "wf-1", "status": status, "finished": bool(done)}).encode())
urllib3 = types.ModuleType("urllib3")
urllib3.PoolManager = Pool
sys.modules["urllib3"] = urllib3

import deprov
deprov.time = types.SimpleNamespace(time=lambda: now[0], sleep=lambda s: now.__setitem__(0, now[0] + s))

class Context:
    invoked_function_arn = "arn"
    def __init__(self):
        self.started = now[0]
    def get_remaining_time_in_millis(self):
        return (900 - (now[0] - self.started)) * 1000

event = {"RequestType": "Delete", "RequestId": "req-1", "ResourceProperties": case.get("props", {})}
while event is not None:
    out["next"] = None
    deprov.handler(event, Context())
    event = out["next"]
print(json.dumps(out))
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run.py"), []byte(harness), 0o600))

	type result struct {
		Status  string           `json:"status"`
		Reason  string           `json:"reason"`
		Elapsed float64          `json:"elapsed"`
		Invokes int              `json:"invokes"`
		Bodies  []map[string]any `json:"bodies"`
	}
	run := func(t *testing.T, c map[string]any) result {
		cmd := exec.Command("python3", filepath.Join(dir, "run.py"), string(mustJSON(t, c)))
		cmd.Env = append(os.Environ(), "PYTHONPATH="+dir, "NUON_SECRET_ARN=arn", "NUON_SECRET_REGION=us-east-1",
			"NUON_DEPROVISION_URL=https://api.example.com/deprovision")
		raw, err := cmd.CombinedOutput()
		require.NoError(t, err, string(raw))
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		var res result
		require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &res))
		return res
	}

	t.Run("an earlier wait hands over on timeout", func(t *testing.T) {
		res := run(t, map[string]any{"props": map[string]any{"OnTimeout": "continue"}})
		assert.Equal(t, "SUCCESS", res.Status)
		assert.GreaterOrEqual(t, res.Elapsed, 3300.0)
		assert.Less(t, res.Elapsed, 3600.0, "must answer before ServiceTimeout")
		assert.Positive(t, res.Invokes)
		assert.Empty(t, res.Bodies[0]["workflow_id"])
		last := res.Bodies[len(res.Bodies)-1]
		assert.Equal(t, "wf-1", last["workflow_id"])
		assert.Equal(t, true, last["hand_off"])
		assert.Equal(t, false, res.Bodies[len(res.Bodies)-2]["hand_off"])
	})
	t.Run("the last wait fails on timeout", func(t *testing.T) {
		res := run(t, map[string]any{})
		assert.Equal(t, "FAILED", res.Status)
		assert.Contains(t, res.Reason, "wf-1")
		assert.Contains(t, res.Reason, "cancelled in Nuon")
		assert.Equal(t, false, res.Bodies[len(res.Bodies)-1]["hand_off"])
	})
	t.Run("a failed deprovision fails every wait", func(t *testing.T) {
		res := run(t, map[string]any{"finish_at": 3, "final": "error", "props": map[string]any{"OnTimeout": "continue"}})
		assert.Equal(t, "FAILED", res.Status)
	})
	t.Run("scattered errors do not add up", func(t *testing.T) {
		res := run(t, map[string]any{"fail_even": true, "finish_at": 61})
		assert.Equal(t, "SUCCESS", res.Status)
	})
	t.Run("errors in a row give up", func(t *testing.T) {
		res := run(t, map[string]any{"fail_all": true})
		assert.Equal(t, "FAILED", res.Status)
		assert.Len(t, res.Bodies, 10)
	})
}
