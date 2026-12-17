package cloudformation

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const boundaryTestInstall = marketplaceInstallIDSentinelForTest

func checkBoundaryStatement(t *testing.T, stmt string) ([]any, error) {
	t.Helper()
	contents := fmt.Sprintf(`{"Version":"2012-10-17","Statement":[%s]}`, strings.ReplaceAll(stmt, "INSTALL", boundaryTestInstall))
	return checkWorkloadBoundary(WorkloadBoundary{Name: "app", Contents: contents}, boundaryTestInstall, "install.nuon.co/id")
}

func TestWorkloadBoundaryRejectsGrantsBeyondTheInstall(t *testing.T) {
	for name, stmt := range map[string]string{
		"every action":                    `{"Effect":"Allow","Action":"*","Resource":"*"}`,
		"service wildcard":                `{"Effect":"Allow","Action":"s3:*","Resource":"arn:aws:s3:::INSTALL-data"}`,
		"get wildcard":                    `{"Effect":"Allow","Action":"secretsmanager:Get*","Resource":"arn:aws:secretsmanager:*:*:secret:INSTALL/*"}`,
		"not action":                      `{"Effect":"Allow","NotAction":"iam:*","Resource":"*"}`,
		"not resource":                    `{"Effect":"Allow","Action":"s3:GetObject","NotResource":"arn:aws:s3:::x"}`,
		"unnamed bucket":                  `{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}`,
		"one unnamed resource":            `{"Effect":"Allow","Action":"s3:GetObject","Resource":["arn:aws:s3:::INSTALL-a/*","arn:aws:s3:::other/*"]}`,
		"unnamed secret":                  `{"Effect":"Allow","Action":"secretsmanager:GetSecretValue","Resource":"arn:aws:secretsmanager:*:*:secret:*"}`,
		"create role":                     `{"Effect":"Allow","Action":"iam:CreateRole","Resource":"arn:aws:iam::*:role/INSTALL-x"}`,
		"put role policy":                 `{"Effect":"Allow","Action":"iam:PutRolePolicy","Resource":"arn:aws:iam::*:role/INSTALL-x"}`,
		"attach role policy":              `{"Effect":"Allow","Action":"iam:AttachRolePolicy","Resource":"arn:aws:iam::*:role/INSTALL-x"}`,
		"create policy version":           `{"Effect":"Allow","Action":"iam:CreatePolicyVersion","Resource":"arn:aws:iam::*:policy/INSTALL-x"}`,
		"update trust policy":             `{"Effect":"Allow","Action":"iam:UpdateAssumeRolePolicy","Resource":"arn:aws:iam::*:role/INSTALL-x"}`,
		"remove boundary":                 `{"Effect":"Allow","Action":"iam:DeleteRolePermissionsBoundary","Resource":"arn:aws:iam::*:role/INSTALL-x"}`,
		"assume role":                     `{"Effect":"Allow","Action":"sts:AssumeRole","Resource":"arn:aws:iam::*:role/INSTALL-x"}`,
		"pass any role":                   `{"Effect":"Allow","Action":"iam:PassRole","Resource":"*","Condition":{"StringEquals":{"iam:PassedToService":"ec2.amazonaws.com"}}}`,
		"pass role to any service":        `{"Effect":"Allow","Action":"iam:PassRole","Resource":"arn:aws:iam::*:role/INSTALL-x"}`,
		"pass role with negated service":  `{"Effect":"Allow","Action":"iam:PassRole","Resource":"arn:aws:iam::*:role/INSTALL-x","Condition":{"StringNotEquals":{"iam:PassedToService":"ec2.amazonaws.com"}}}`,
		"pass role with wildcard service": `{"Effect":"Allow","Action":"iam:PassRole","Resource":"arn:aws:iam::*:role/INSTALL-x","Condition":{"StringLike":{"iam:PassedToService":"*.amazonaws.com"}}}`,
		"terminate any instance":          `{"Effect":"Allow","Action":"ec2:TerminateInstances","Resource":"*"}`,
		"user agent with install id":      `{"Effect":"Allow","Action":"s3:GetObject","Resource":"*","Condition":{"StringEquals":{"aws:UserAgent":"INSTALL"}}}`,
		"request tag on secret read":      `{"Effect":"Allow","Action":"secretsmanager:GetSecretValue","Resource":"*","Condition":{"StringEquals":{"aws:RequestTag/install.nuon.co/id":"INSTALL"}}}`,
		"request tag on kms decrypt":      `{"Effect":"Allow","Action":"kms:Decrypt","Resource":"*","Condition":{"StringEquals":{"aws:RequestTag/install.nuon.co/id":"INSTALL"}}}`,
		"request tag on stack update":     `{"Effect":"Allow","Action":"cloudformation:UpdateStack","Resource":"*","Condition":{"StringEquals":{"aws:RequestTag/install.nuon.co/id":"INSTALL"}}}`,
		"stringlike on resource tag":      `{"Effect":"Allow","Action":"kms:Decrypt","Resource":"*","Condition":{"StringLike":{"aws:ResourceTag/install.nuon.co/id":"*INSTALL*"}}}`,
		"batch get secret value":          `{"Effect":"Allow","Action":"secretsmanager:BatchGetSecretValue","Resource":"*"}`,
		"request tag on disk copies":      `{"Effect":"Allow","Action":["ec2:CreateVolume","ec2:CopySnapshot","ec2:CreateImage"],"Resource":"*","Condition":{"StringEquals":{"aws:RequestTag/install.nuon.co/id":"INSTALL"}}}`,
		"request tag on tagging":          `{"Effect":"Allow","Action":"secretsmanager:TagResource","Resource":"*","Condition":{"StringEquals":{"aws:RequestTag/install.nuon.co/id":"INSTALL"}}}`,
		"any ssm document":                `{"Effect":"Allow","Action":"ssm:GetDocument","Resource":"*"}`,
		"any rds db user":                 `{"Effect":"Allow","Action":"rds-db:connect","Resource":"arn:aws:rds-db:*:*:dbuser:*"}`,
		"wildcard rds db user":            `{"Effect":"Allow","Action":"rds-db:connect","Resource":"arn:aws:rds-db:*:*:dbuser:*/*"}`,
		"wildcard user on rds cluster":    `{"Effect":"Allow","Action":"rds-db:connect","Resource":"arn:aws:rds-db:*:*:dbuser:cluster-123/*"}`,
		"vpc condition on bucket":         `{"Effect":"Allow","Action":"s3:GetObject","Resource":"*","Condition":{"ArnEquals":{"ec2:Vpc":"arn:aws:ec2:*:*:vpc/${nuon:VpcId}"}}}`,
		"volume tag on instances":         `{"Effect":"Allow","Action":"ec2:RunInstances","Resource":"*","Condition":{"StringEquals":{"aws:RequestTag/ebs.csi.aws.com/cluster":"true"}}}`,
		"caller vpc on buckets":           `{"Effect":"Allow","Action":"s3:GetObject","Resource":"*","Condition":{"StringEquals":{"aws:SourceVpc":"${nuon:VpcId}"}}}`,
		"caller vpc on every function":    `{"Effect":"Allow","Action":"lambda:InvokeFunction","Resource":"arn:aws:lambda:*:*:function:*","Condition":{"StringEquals":{"aws:SourceVpc":"${nuon:VpcId}"}}}`,
		"functions from another vpc":      `{"Effect":"Allow","Action":"lambda:InvokeFunction","Resource":"arn:aws:lambda:*:*:function:*-app","Condition":{"StringEquals":{"aws:SourceVpc":"vpc-123"}}}`,
		"negated install tag":             `{"Effect":"Allow","Action":"ec2:TerminateInstances","Resource":"*","Condition":{"StringNotEquals":{"aws:ResourceTag/install.nuon.co/id":"INSTALL"}}}`,
		"install tag that may be unset":   `{"Effect":"Allow","Action":"ec2:TerminateInstances","Resource":"*","Condition":{"StringEqualsIfExists":{"aws:ResourceTag/install.nuon.co/id":"INSTALL"}}}`,
		"logs outside lambda":             `{"Effect":"Allow","Action":"logs:PutLogEvents","Resource":"*"}`,
		"any parameter":                   `{"Effect":"Allow","Action":"ssm:GetParameter","Resource":"*"}`,
		"microvm of another install":      `{"Effect":"Allow","Action":"lambda:RunMicrovm","Resource":"arn:aws:lambda:*:*:microvm-image:*"}`,
		"create any connector":            `{"Effect":"Allow","Action":"lambda:CreateNetworkConnector","Resource":"*"}`,
		"snapshot any volume":             `{"Effect":"Allow","Action":"ec2:CreateSnapshot","Resource":"*","Condition":{"StringEquals":{"aws:RequestTag/ebs.csi.aws.com/cluster":"true"}}}`,
		"delete any volume":               `{"Effect":"Allow","Action":"ec2:DeleteVolume","Resource":"*","Condition":{"StringEquals":{"aws:RequestTag/ebs.csi.aws.com/cluster":"true"}}}`,
		"tag any resource":                `{"Effect":"Allow","Action":"ec2:CreateTags","Resource":"*"}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := checkBoundaryStatement(t, stmt)
			require.ErrorContains(t, err, `workload boundary "app" reaches beyond the install`)
		})
	}
}

func TestWorkloadBoundaryAcceptsInstallScopedGrants(t *testing.T) {
	for name, stmt := range map[string]string{
		"microvm images":          `{"Effect":"Allow","Action":["lambda:RunMicrovm","lambda:TagResource"],"Resource":"arn:aws:lambda:*:*:microvm-image:app-INSTALL-*"}`,
		"microvm create":          `{"Effect":"Allow","Action":["lambda:CreateMicrovmImage","lambda:PassNetworkConnector","lambda:ListMicrovms"],"Resource":"*"}`,
		"describe":                `{"Effect":"Allow","Action":["ec2:Describe*","ecr:GetAuthorizationToken"],"Resource":"*"}`,
		"named bucket":            `{"Effect":"Allow","Action":"s3:PutObject","Resource":"arn:aws:s3:::acme-INSTALL-data/*"}`,
		"install tag":             `{"Effect":"Allow","Action":"kms:Decrypt","Resource":"arn:aws:kms:*:*:key/*","Condition":{"StringEquals":{"aws:ResourceTag/install.nuon.co/id":"INSTALL"}}}`,
		"create with request tag": `{"Effect":"Allow","Action":["ec2:CreateFleet","ec2:RunInstances"],"Resource":"*","Condition":{"StringEquals":{"aws:RequestTag/eks:eks-cluster-name":"le-INSTALL"}}}`,
		"service resource tag":    `{"Effect":"Allow","Action":"ec2:CreateTags","Resource":"*","Condition":{"StringEquals":{"ec2:ResourceTag/eks:cluster-name":"le-INSTALL"}}}`,
		"tagged new volume":       `{"Effect":"Allow","Action":"ec2:CreateVolume","Resource":"arn:aws:ec2:*:*:volume/*","Condition":{"StringEquals":{"aws:RequestTag/install.nuon.co/id":"INSTALL"}}}`,
		"aws ssm document":        `{"Effect":"Allow","Action":"ssm:GetDocument","Resource":"arn:aws:ssm:*::document/AWS-*"}`,
		"pass named role":         `{"Effect":"Allow","Action":"iam:PassRole","Resource":"arn:aws:iam::*:role/INSTALL-fn","Condition":{"StringEquals":{"iam:PassedToService":"lambda.amazonaws.com"}}}`,
		"volumes":                 `{"Effect":"Allow","Action":"ec2:DeleteVolume","Resource":"*","Condition":{"StringEquals":{"aws:ResourceTag/ebs.csi.aws.com/cluster":"true"}}}`,
		"functions in vpc":        `{"Effect":"Allow","Action":"lambda:InvokeFunction","Resource":"arn:aws:lambda:*:*:function:*-app","Condition":{"StringEquals":{"aws:SourceVpc":"${nuon:VpcId}"}}}`,
		"interfaces in vpc":       `{"Effect":"Allow","Action":"ec2:DeleteNetworkInterface","Resource":"*","Condition":{"ArnEquals":{"ec2:Vpc":"arn:aws:ec2:*:*:vpc/${nuon:VpcId}"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := checkBoundaryStatement(t, stmt)
			require.NoError(t, err)
		})
	}
}

func TestWorkloadBoundaryKeepsUnscopableActionsInTheStackRegion(t *testing.T) {
	out, err := checkBoundaryStatement(t, `{"Sid":"Net","Effect":"Allow","Action":["ec2:Describe*","ec2:CreateNetworkInterface"],"Resource":"*"}`)
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	assert.JSONEq(t, `[
		{"Sid":"Net","Effect":"Allow","Action":"ec2:Describe*","Resource":["*"]},
		{"Sid":"NetRegional","Effect":"Allow","Action":"ec2:CreateNetworkInterface","Resource":["*"],"Condition":{"StringEquals":{"aws:RequestedRegion":{"Ref":"AWS::Region"}}}}
	]`, string(raw))

	out, err = checkBoundaryStatement(t, `{"Effect":"Allow","Action":"rds-db:connect","Resource":"arn:aws:rds-db:*:*:dbuser:*/app"}`)
	require.NoError(t, err)
	assert.Equal(t, []any{map[string]any{"Fn::Sub": "arn:aws:rds-db:${AWS::Region}:${AWS::AccountId}:dbuser:*/app"}}, out[0].(map[string]any)["Resource"])
}

func TestWorkloadBoundaryAllowsImagePullsFromOtherAccounts(t *testing.T) {
	out, err := checkBoundaryStatement(t, `{"Effect":"Allow","Action":["ecr:BatchGetImage","ecr:GetDownloadUrlForLayer"],"Resource":"arn:aws:ecr:*:*:repository/*"}`)
	require.NoError(t, err)
	require.Len(t, out, 1)
	assert.Equal(t, []any{"arn:aws:ecr:*:*:repository/*"}, out[0].(map[string]any)["Resource"])
	assert.NotContains(t, out[0], "Condition")

	_, err = checkBoundaryStatement(t, `{"Effect":"Allow","Action":"ecr:PutImage","Resource":"arn:aws:ecr:*:*:repository/*"}`)
	require.ErrorContains(t, err, "ecr:PutImage reaches beyond the install")
}

func declaredBoundaryResources(t *testing.T, boundaries []WorkloadBoundary) (map[string]any, error) {
	t.Helper()
	runnerRole := func(name string) map[string]any {
		return map[string]any{"Type": "AWS::IAM::Role", "Properties": map[string]any{
			"RoleName":          boundaryTestInstall + "-" + name,
			"Tags":              []any{map[string]any{"Key": TagKeyRunnerAssumable, "Value": "true"}},
			"ManagedPolicyArns": []any{map[string]any{"Ref": "Shared"}},
			"Policies": []any{map[string]any{"PolicyName": "roles", "PolicyDocument": map[string]any{
				"Version": "2012-10-17",
				"Statement": []any{map[string]any{
					"Effect": "Allow", "Action": []any{"iam:CreateRole", "iam:PutRolePolicy", "iam:GetRole"},
					"Resource": "arn:aws:iam::*:role/" + boundaryTestInstall + "-*",
				}},
			}}},
		}}
	}
	resources := map[string]any{
		"Provision":   runnerRole("provision"),
		"Maintenance": runnerRole("maintenance"),
		"Shared": map[string]any{"Type": "AWS::IAM::ManagedPolicy", "Properties": map[string]any{
			"ManagedPolicyName": boundaryTestInstall + "-shared",
			"PolicyDocument": map[string]any{"Version": "2012-10-17", "Statement": []any{
				map[string]any{"Effect": "Allow", "Action": "ec2:Describe*", "Resource": "*"},
			}},
		}},
		"PhoneHomeProps": map[string]any{"Type": "AWS::CloudFormation::CustomResource", "Properties": map[string]any{}},
	}
	if err := addDeclaredWorkloadBoundaries(resources, boundaries, boundaryTestInstall, "install.nuon.co/id"); err != nil {
		return nil, err
	}
	if err := finishDeclaredWorkloadBoundaries(resources, boundaries, ""); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(resources)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out, nil
}

func boundaryFixture() []WorkloadBoundary {
	return []WorkloadBoundary{
		{Name: "nodes", Contents: `{"Statement":[{"Effect":"Allow","Action":"ec2:Describe*","Resource":"*"}]}`},
		{Name: "app", Contents: strings.ReplaceAll(`{"Statement":[
			{"Effect":"Allow","Action":"iam:PassRole","Resource":"arn:aws:iam::*:role/INSTALL-*","Condition":{"StringEquals":{"iam:PassedToService":"lambda.amazonaws.com"}}},
			{"Effect":"Allow","Action":"lambda:InvokeFunction","Resource":"arn:aws:lambda:*:*:function:INSTALL-*"},
			{"Effect":"Allow","Action":"secretsmanager:GetSecretValue","Resource":"arn:aws:secretsmanager:*:*:secret:INSTALL/*"}
		]}`, "INSTALL", boundaryTestInstall)},
	}
}

func policyStatement(t *testing.T, resources map[string]any, id, sid string) map[string]any {
	t.Helper()
	require.Contains(t, resources, id)
	doc := resources[id].(map[string]any)["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)
	for _, s := range doc["Statement"].([]any) {
		if stmt := s.(map[string]any); stmt["Sid"] == sid {
			return stmt
		}
	}
	require.Failf(t, "missing statement", "%s has no %s", id, sid)
	return nil
}

func TestRunnerGuardProtectsRolesPoliciesAndBoundaries(t *testing.T) {
	resources, err := declaredBoundaryResources(t, boundaryFixture())
	require.NoError(t, err)

	changes := policyStatement(t, resources, runnerGuardID, "DenyRunnerAndBoundaryChanges")
	assert.Equal(t, "Deny", changes["Effect"])
	raw, _ := json.Marshal(changes["Resource"])
	for _, want := range []string{
		"role/" + boundaryTestInstall + "-provision", "role/" + boundaryTestInstall + "-maintenance",
		"role/*-runner-instance", "role/nuon-setup-guard-*", "role/nuon-deprovision-*",
		`{"Ref":"Shared"}`, "${AWS::StackName}-boundary-nodes", "${AWS::StackName}-boundary-app",
	} {
		assert.Contains(t, string(raw), want)
	}
	for _, action := range []any{"iam:PassRole", "iam:PutRole*", "iam:AttachRolePolicy", "iam:CreatePolicyVersion", "iam:Update*", "sts:AssumeRole"} {
		assert.Contains(t, changes["Action"], action)
	}

	create := policyStatement(t, resources, runnerGuardID, "DenyRoleWithoutBoundary")
	allowed := create["Condition"].(map[string]any)["StringNotEquals"].(map[string]any)["iam:PermissionsBoundary"]
	assert.Len(t, allowed, 2)
	assert.Equal(t, "*", policyStatement(t, resources, runnerGuardID, "DenyBoundaryRemoval")["Resource"])
	assert.Equal(t, map[string]any{"Ref": "AWS::StackId"}, policyStatement(t, resources, runnerGuardID, "DenyInstallStackChanges")["Resource"])

	for _, id := range []string{"Provision", "Maintenance"} {
		props := resources[id].(map[string]any)["Properties"].(map[string]any)
		assert.Contains(t, props["ManagedPolicyArns"], map[string]any{"Ref": runnerGuardID}, id)
		assert.NotContains(t, props, "PermissionsBoundary", id)
	}
}

func TestRunnerCreatesRolesOnlyWithADeclaredBoundary(t *testing.T) {
	resources, err := declaredBoundaryResources(t, boundaryFixture())
	require.NoError(t, err)

	want := []any{map[string]any{"Ref": "WorkloadBoundaryNodes"}, map[string]any{"Ref": "WorkloadBoundaryApp"}}
	for _, id := range []string{"Provision", "Maintenance"} {
		policies := resources[id].(map[string]any)["Properties"].(map[string]any)["Policies"].([]any)
		for _, s := range policies[0].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any) {
			stmt := s.(map[string]any)
			actions := extractStringList(stmt["Action"])
			if len(actions) == 1 && actions[0] == "iam:GetRole" {
				continue
			}
			assert.ElementsMatch(t, []string{"iam:CreateRole", "iam:PutRolePolicy"}, actions)
			assert.Equal(t, want, stmt["Condition"].(map[string]any)["StringEquals"].(map[string]any)["iam:PermissionsBoundary"])
		}
	}

	outputs := resources["PhoneHomeProps"].(map[string]any)["Properties"].(map[string]any)["workload_boundary_arns"]
	assert.Equal(t, map[string]any{"nodes": want[0], "app": want[1]}, outputs)
}

func TestWorkloadBoundaryDeniesControlPlaneAccess(t *testing.T) {
	resources, err := declaredBoundaryResources(t, boundaryFixture())
	require.NoError(t, err)

	pass, _ := json.Marshal(policyStatement(t, resources, "WorkloadBoundaryApp", "DenyPassingRunnerRoles")["Resource"])
	assert.Contains(t, string(pass), "role/"+boundaryTestInstall+"-provision")
	assert.Contains(t, string(pass), "role/*-runner-instance")
	policyStatement(t, resources, "WorkloadBoundaryApp", "DenyControlPlaneLambdas")
	assert.Equal(t, map[string]any{"Ref": MarketplaceSecretParam}, policyStatement(t, resources, "WorkloadBoundaryApp", "DenyDeploymentSecret")["Resource"])
}

func TestWorkloadBoundaryLimits(t *testing.T) {
	var buckets []string
	for i := range 120 {
		buckets = append(buckets, fmt.Sprintf(`"arn:aws:s3:::%s-bucket-%03d/*"`, boundaryTestInstall, i))
	}
	_, err := declaredBoundaryResources(t, []WorkloadBoundary{{
		Name: "app", Contents: `{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":[` + strings.Join(buckets, ",") + `]}]}`,
	}})
	require.ErrorContains(t, err, `workload boundary "app" is`)

	same := boundaryFixture()[0]
	_, err = declaredBoundaryResources(t, []WorkloadBoundary{same, same})
	require.ErrorContains(t, err, "must be unique")
}

func TestQuoteZeroParameterDefaults(t *testing.T) {
	params := map[string]any{
		"Zero": map[string]any{"Type": "Number", "Default": float64(0)},
		"One":  map[string]any{"Type": "Number", "Default": float64(1)},
		"None": map[string]any{"Type": "Number"},
	}
	quoteZeroParameterDefaults(params)
	assert.Equal(t, map[string]any{
		"Zero": map[string]any{"Type": "Number", "Default": "0"},
		"One":  map[string]any{"Type": "Number", "Default": float64(1)},
		"None": map[string]any{"Type": "Number"},
	}, params)
}
