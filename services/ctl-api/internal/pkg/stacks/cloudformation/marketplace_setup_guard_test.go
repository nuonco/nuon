package cloudformation

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSetupGuardTemplateWiringAndInlineSize(t *testing.T) {
	require.Less(t, len(setupGuardCode), lambdaInlineCodeLimit)

	const installSentinel = "mpinstall0000000000000000a"
	tpl := map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(installSentinel),
			"DataBucket": map[string]any{
				"Type": "AWS::S3::Bucket",
				"Properties": map[string]any{
					"BucketName": "acme-" + installSentinel,
				},
			},
		},
	}
	raw, err := json.Marshal(tpl)
	require.NoError(t, err)

	out, err := ToMarketplaceTemplate(raw, []MarketplaceIdentity{
		{Sentinel: installSentinel, SecretKey: "install_id"},
	}, nil)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	resources := got["Resources"].(map[string]any)

	require.Contains(t, resources, setupGuardID)
	require.Contains(t, resources, setupGuardFunctionID)
	require.Contains(t, resources, setupGuardRoleID)

	fnProps := resources[setupGuardFunctionID].(map[string]any)["Properties"].(map[string]any)
	envVars := fnProps["Environment"].(map[string]any)["Variables"].(map[string]any)
	require.Equal(t, "https://api.example.com/v1/aws-marketplace/agreement-check", envVars["NUON_AGREEMENT_CHECK_URL"])

	bucketDeps := resources["DataBucket"].(map[string]any)["DependsOn"].([]any)
	require.Contains(t, bucketDeps, setupGuardID)
}

func TestSetupGuardRuntimeCases(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}

	var seenAuth, seenBody string
	active := true
	failHTTP := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		seenBody = string(b)
		if failHTTP {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"active": active})
	}))
	defer srv.Close()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "guard.py"), []byte(setupGuardCode), 0o600))
	harness := `import json, os, sys, types

captured = {}
cfn = types.ModuleType("cfnresponse")
cfn.SUCCESS = "SUCCESS"
cfn.FAILED = "FAILED"
def send(event, context, status, data, physical_id, reason=""):
    captured["status"] = status
    captured["reason"] = reason
cfn.send = send
sys.modules["cfnresponse"] = cfn

boto3 = types.ModuleType("boto3")
class FakeSM:
    def describe_secret(self, SecretId):
        if os.environ.get("FAKE_SM_ERROR") == "1":
            raise RuntimeError("boom")
        tags = json.loads(os.environ.get("FAKE_TAGS", "[]"))
        return {"Tags": tags}
    def get_secret_value(self, SecretId):
        return {"SecretString": os.environ["FAKE_SECRET_STRING"]}
boto3.client = lambda svc, region_name=None: FakeSM()
sys.modules["boto3"] = boto3

import guard
guard.handler({"RequestType": os.environ["REQ_TYPE"]}, None)
print(json.dumps(captured))
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run.py"), []byte(harness), 0o600))

	runGuard := func(reqType, actualRegion, secretJSON, tagsJSON string) (string, string) {
		cmd := exec.Command("python3", filepath.Join(dir, "run.py"))
		cmd.Env = append(os.Environ(),
			"PYTHONPATH="+dir,
			"REQ_TYPE="+reqType,
			"AWS_REGION="+actualRegion,
			"NUON_SECRET_ARN=arn:aws:secretsmanager:us-east-1:123456789012:secret:test",
			"NUON_SECRET_REGION=us-east-1",
			"NUON_AGREEMENT_CHECK_URL="+srv.URL,
			"FAKE_SECRET_STRING="+secretJSON,
			"FAKE_TAGS="+tagsJSON,
		)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		var res map[string]string
		require.NoError(t, json.Unmarshal(out, &res))
		return res["status"], res["reason"]
	}

	status, _ := runGuard("Delete", "us-west-2", `{}`, `[]`)
	require.Equal(t, "SUCCESS", status)

	status, reason := runGuard("Create", "us-east-1", `{"pending":true}`, `[]`)
	require.Equal(t, "FAILED", status)
	require.Contains(t, reason, "Setup is not finished")

	status, reason = runGuard("Create", "us-west-2", `{"install_id":"inl_1","region":"us-east-1"}`, `[]`)
	require.Equal(t, "FAILED", status)
	require.Contains(t, reason, "registered for us-east-1")

	status, reason = runGuard("Create", "us-east-1", `{"install_id":"inl_1","region":"us-east-1"}`, `[{"Key":"expirationDate","Value":"2020-01-01T00:00:00Z"}]`)
	require.Equal(t, "FAILED", status)
	require.Contains(t, reason, "Your setup expired on")

	active = false
	status, reason = runGuard("Create", "us-east-1", `{"install_id":"inl_1","region":"us-east-1","agreement_id":"agmt-1","phone_home_token":"tok123"}`, `[{"Key":"expirationDate","Value":"2099-01-01T00:00:00Z"}]`)
	require.Equal(t, "FAILED", status)
	require.Contains(t, reason, "no longer active")
	require.Equal(t, "Bearer tok123", seenAuth)
	require.Contains(t, seenBody, `"agreement_id": "agmt-1"`)

	active = true
	status, _ = runGuard("Create", "us-east-1", `{"install_id":"inl_1","region":"us-east-1","agreement_id":"agmt-1","phone_home_token":"tok123"}`, `[{"Key":"expirationDate","Value":"2099-01-01T00:00:00Z"}]`)
	require.Equal(t, "SUCCESS", status)

	failHTTP = true
	status, _ = runGuard("Update", "us-east-1", `{"install_id":"inl_1","region":"us-east-1"}`, `[{"Key":"expirationDate","Value":"2020-01-01T00:00:00Z"}]`)
	require.Equal(t, "SUCCESS", status)
}
