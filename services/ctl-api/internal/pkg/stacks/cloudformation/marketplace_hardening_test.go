package cloudformation

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func boundaryStatement(t *testing.T, boundary map[string]any, sid string) map[string]any {
	t.Helper()
	for _, raw := range boundary["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any) {
		if st := raw.(map[string]any); st["Sid"] == sid {
			return st
		}
	}
	t.Fatalf("boundary has no statement %s", sid)
	return nil
}

func subStrings(t *testing.T, resources any) []string {
	t.Helper()
	var out []string
	for _, r := range extractAnyList(resources) {
		out = append(out, r.(map[string]any)["Fn::Sub"].(string))
	}
	return out
}

func TestBoundaryDeniesControlPlaneRolesAndLambdas(t *testing.T) {
	boundary := compileBoundary(t,
		map[string]any{"Effect": "Allow", "Action": "s3:ListAllMyBuckets", "Resource": "*"},
	)

	roles := boundaryStatement(t, boundary, "DenyRunnerAndBoundaryChanges")
	require.Equal(t, "Deny", roles["Effect"])
	require.Subset(t, extractStringList(roles["Action"]), []string{"sts:AssumeRole", "iam:PassRole", "iam:PutRole*", "iam:Update*", "iam:DeleteRole*", "iam:AttachRolePolicy"})
	require.ElementsMatch(t, []string{
		"arn:${AWS::Partition}:iam::${AWS::AccountId}:role/*-runner-instance",
		"arn:${AWS::Partition}:iam::${AWS::AccountId}:role/*-phone-home",
		"arn:${AWS::Partition}:iam::${AWS::AccountId}:role/nuon-setup-guard-*",
		"arn:${AWS::Partition}:iam::${AWS::AccountId}:role/nuon-deprovision-*",
		"arn:${AWS::Partition}:iam::${AWS::AccountId}:role/nuon-install*",
	}, subStrings(t, roles["Resource"].([]any)[:5]))

	lambdas := boundaryStatement(t, boundary, "DenyControlPlaneLambdas")
	require.Equal(t, "Deny", lambdas["Effect"])
	require.ElementsMatch(t, []string{
		"lambda:UpdateFunction*", "lambda:PublishVersion", "lambda:*Alias", "lambda:AddPermission",
		"lambda:RemovePermission", "lambda:DeleteFunction*", "lambda:PutFunction*", "lambda:Invoke*",
	}, extractStringList(lambdas["Action"]))
	require.ElementsMatch(t, []string{
		"arn:${AWS::Partition}:lambda:*:${AWS::AccountId}:function:nuon-setup-guard-*",
		"arn:${AWS::Partition}:lambda:*:${AWS::AccountId}:function:nuon-deprovision-*",
		"arn:${AWS::Partition}:lambda:*:${AWS::AccountId}:function:*-RunnerPhoneHome-*",
	}, subStrings(t, lambdas["Resource"]))
}

func TestControlPlaneDeniesMatchTheNamesTheCompilerEmits(t *testing.T) {
	resources := compile(t, map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
		"Role":              roleWithStatements(map[string]any{"Effect": "Allow", "Action": "s3:ListAllMyBuckets", "Resource": "*"}),
	})

	nameBody := func(id, prop string) string {
		props := resources[id].(map[string]any)["Properties"].(map[string]any)
		return props[prop].(map[string]any)["Fn::Sub"].([]any)[0].(string)
	}
	require.True(t, strings.HasPrefix(nameBody(setupGuardRoleID, "RoleName"), "nuon-setup-guard-"))
	require.True(t, strings.HasPrefix(nameBody(deprovisionRoleID, "RoleName"), "nuon-deprovision-"))
	require.True(t, strings.HasPrefix(nameBody(setupGuardFunctionID, "FunctionName"), "nuon-setup-guard-"))
	require.True(t, strings.HasPrefix(nameBody(deprovisionFunctionID, "FunctionName"), "nuon-deprovision-"))
}

func TestMarketplaceRejectsRoleNamesOutsideTheInstallPrefix(t *testing.T) {
	const runnerSentinel = "mprunner00000000000000000a"
	compileRole := func(roleName any) error {
		role := roleWithStatements(map[string]any{"Effect": "Allow", "Action": "s3:ListAllMyBuckets", "Resource": "*"})
		props := role["Properties"].(map[string]any)
		if roleName != nil {
			props["RoleName"] = roleName
		}
		raw, err := json.Marshal(map[string]any{"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
			"Role":              role,
		}})
		require.NoError(t, err)
		_, err = ToMarketplaceTemplate(raw, []MarketplaceIdentity{
			{Sentinel: wideningSentinel, SecretKey: "install_id"},
			{Sentinel: runnerSentinel, SecretKey: "runner_id"},
			{Sentinel: "mpphonehome00000000000000a", SecretKey: "phone_home_id"},
		}, nil)
		return err
	}

	cases := map[string]struct {
		name    any
		wantErr bool
	}{
		"no name":                   {name: nil},
		"no value":                  {name: map[string]any{"Ref": "AWS::NoValue"}},
		"install prefix":            {name: wideningSentinel + "-provision"},
		"install prefix in a sub":   {name: map[string]any{"Fn::Sub": wideningSentinel + "-${AWS::Region}"}},
		"install prefix in a sub 2": {name: map[string]any{"Fn::Sub": []any{wideningSentinel + "-${Suffix}", map[string]any{"Suffix": "x"}}}},
		"install prefix in a join":  {name: map[string]any{"Fn::Join": []any{"-", []any{wideningSentinel, "provision"}}}},
		"runner prefix":             {name: runnerSentinel + "-runner-instance"},
		"literal name":              {name: "acme-break-glass", wantErr: true},
		"install id mid-name":       {name: "acme-" + wideningSentinel, wantErr: true},
		"phone home id prefix":      {name: "mpphonehome00000000000000a-role", wantErr: true},
		"stack name prefix":         {name: map[string]any{"Fn::Sub": "${AWS::StackName}-role"}, wantErr: true},
		"reference":                 {name: map[string]any{"Ref": "RoleNameParam"}, wantErr: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := compileRole(tc.name)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), "{{.nuon.install.id}}-<name>")
		})
	}
}

func TestMarketplaceNamesUnnamedRolesAfterTheInstall(t *testing.T) {
	compileRoles := func(roles map[string]any) (map[string]any, error) {
		resources := map[string]any{"PhoneHomeFunction": phoneHomeFixture(wideningSentinel)}
		for id, role := range roles {
			resources[id] = role
		}
		raw, err := json.Marshal(map[string]any{"Resources": resources})
		require.NoError(t, err)
		out, err := ToMarketplaceTemplate(raw, []MarketplaceIdentity{{Sentinel: wideningSentinel, SecretKey: "install_id"}}, nil)
		if err != nil {
			return nil, err
		}
		var got map[string]any
		require.NoError(t, json.Unmarshal(out, &got))
		return got["Resources"].(map[string]any), nil
	}
	renderedName := func(t *testing.T, resources map[string]any, id string) string {
		t.Helper()
		sub := resources[id].(map[string]any)["Properties"].(map[string]any)["RoleName"].(map[string]any)["Fn::Sub"].([]any)
		require.Contains(t, sub[1].(map[string]any), "MarketplaceInstallId")
		return strings.ReplaceAll(sub[0].(string), "${MarketplaceInstallId}", wideningSentinel)
	}
	unnamed := func() map[string]any {
		return roleWithStatements(map[string]any{"Effect": "Allow", "Action": "s3:ListAllMyBuckets", "Resource": "*"})
	}
	noValue := func() map[string]any {
		role := unnamed()
		role["Properties"].(map[string]any)["RoleName"] = map[string]any{"Ref": "AWS::NoValue"}
		return role
	}

	t.Run("short logical ID", func(t *testing.T) {
		resources, err := compileRoles(map[string]any{"WorkerRole": unnamed(), "OtherRole": noValue()})
		require.NoError(t, err)
		require.Equal(t, wideningSentinel+"-WorkerRole", renderedName(t, resources, "WorkerRole"))
		require.Equal(t, wideningSentinel+"-OtherRole", renderedName(t, resources, "OtherRole"))
	})

	t.Run("long logical ID is truncated to the IAM limit", func(t *testing.T) {
		id := strings.Repeat("A", 80)
		resources, err := compileRoles(map[string]any{id: unnamed()})
		require.NoError(t, err)
		name := renderedName(t, resources, id)
		require.Len(t, name, maxRoleNameChars)
		require.True(t, strings.HasPrefix(name, wideningSentinel+"-AAA"))
	})

	t.Run("truncated names collide", func(t *testing.T) {
		prefix := strings.Repeat("A", 40)
		_, err := compileRoles(map[string]any{prefix + "One": unnamed(), prefix + "Two": unnamed()})
		require.ErrorContains(t, err, "would both be named")
	})

	t.Run("names differing only in case collide", func(t *testing.T) {
		_, err := compileRoles(map[string]any{"Worker": unnamed(), "WORKER": unnamed()})
		require.ErrorContains(t, err, "would both be named")
	})

	t.Run("synthesized name collides with an explicit one", func(t *testing.T) {
		named := unnamed()
		named["Properties"].(map[string]any)["RoleName"] = wideningSentinel + "-worker"
		_, err := compileRoles(map[string]any{"Worker": unnamed(), "Explicit": named})
		require.ErrorContains(t, err, "would both be named")
	})

	t.Run("no install identity", func(t *testing.T) {
		raw, err := json.Marshal(map[string]any{"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
			"Worker":            unnamed(),
		}})
		require.NoError(t, err)
		_, err = ToMarketplaceTemplate(raw, nil, nil)
		require.ErrorContains(t, err, "no install ID to name it after")
	})
}

func TestIsInstallScopedCondition(t *testing.T) {
	pin := map[string]any{"Fn::Sub": []any{"${MarketplaceInstallId}", map[string]any{}}}
	cases := map[string]struct {
		cond map[string]any
		want bool
	}{
		"resource tag pinned": {
			cond: map[string]any{"StringEquals": map[string]any{"aws:ResourceTag/install": pin}},
			want: true,
		},
		"resource tag pinned with another resource tag": {
			cond: map[string]any{"StringEquals": map[string]any{"aws:ResourceTag/install": pin, "aws:ResourceTag/component": "api"}},
			want: true,
		},
		"request tag": {
			cond: map[string]any{"StringEquals": map[string]any{"aws:RequestTag/install": pin}},
		},
		"principal tag": {
			cond: map[string]any{"StringEquals": map[string]any{"aws:PrincipalTag/install": pin}},
		},
		"resource tag beside a request tag": {
			cond: map[string]any{"StringEquals": map[string]any{"aws:ResourceTag/install": pin, "aws:RequestTag/install": pin}},
		},
		"string like": {
			cond: map[string]any{"StringLike": map[string]any{"aws:ResourceTag/install": pin}},
		},
		"wildcard value": {
			cond: map[string]any{"StringEquals": map[string]any{"aws:ResourceTag/install": map[string]any{"Fn::Sub": "${MarketplaceInstallId}*"}}},
		},
		"list value": {
			cond: map[string]any{"StringEquals": map[string]any{"aws:ResourceTag/install": []any{pin, "other"}}},
		},
		"unrelated value": {
			cond: map[string]any{"StringEquals": map[string]any{"aws:ResourceTag/component": "api"}},
		},
		"extra operator": {
			cond: map[string]any{
				"StringEquals": map[string]any{"aws:ResourceTag/install": pin},
				"StringLike":   map[string]any{"aws:PrincipalTag/team": "*"},
			},
		},
		"empty": {cond: map[string]any{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, isInstallScopedCondition(tc.cond))
		})
	}
}

func statementGranting(t *testing.T, boundary map[string]any, action string) map[string]any {
	t.Helper()
	for _, st := range boundaryAllows(t, boundary) {
		if actionCoveredByList(action, extractStringList(st["Action"])) {
			return st
		}
	}
	return nil
}

func TestBoundaryDoesNotWidenOnCallerControlledConditions(t *testing.T) {
	tag := func(key string) map[string]any { return map[string]any{key: wideningSentinel} }
	cases := map[string]map[string]any{
		"request tag":   {"StringEquals": tag("aws:RequestTag/install")},
		"principal tag": {"StringEquals": tag("aws:PrincipalTag/install")},
		"string like":   {"StringLike": tag("aws:ResourceTag/install")},
	}
	for name, cond := range cases {
		t.Run(name, func(t *testing.T) {
			boundary := compileBoundary(t,
				map[string]any{"Effect": "Allow", "Action": []any{"ec2:CreateThing", "ec2:DeleteThing"}, "Resource": "*", "Condition": cond},
			)
			require.NotNil(t, statementGranting(t, boundary, "ec2:CreateThing"))
			require.Nil(t, statementGranting(t, boundary, "ec2:UpdateOther"), "condition must not widen to ec2:*")
		})
	}

	t.Run("resource tag still widens", func(t *testing.T) {
		boundary := compileBoundary(t,
			map[string]any{"Effect": "Allow", "Action": []any{"ec2:CreateThing", "ec2:DeleteThing"}, "Resource": "*", "Condition": map[string]any{"StringEquals": tag("aws:ResourceTag/install")}},
		)
		require.NotNil(t, statementGranting(t, boundary, "ec2:UpdateOther"))
	})
}

func TestBoundaryFoldsMultiKeyStatementsOnlyIntoResourceTagParents(t *testing.T) {
	statements := func(parentKey string) []any {
		return []any{
			map[string]any{"Effect": "Allow", "Action": "ec2:CreateThing", "Resource": "*", "Condition": map[string]any{"StringEquals": map[string]any{parentKey: wideningSentinel}}},
			map[string]any{"Effect": "Allow", "Action": "ec2:DeleteThing", "Resource": "*", "Condition": map[string]any{"StringEquals": map[string]any{
				parentKey:                   wideningSentinel,
				"aws:ResourceTag/component": "api",
			}}},
		}
	}
	conditionKeys := func(st map[string]any) int {
		return len(st["Condition"].(map[string]any)["StringEquals"].(map[string]any))
	}

	t.Run("request tag parent keeps the narrower child", func(t *testing.T) {
		boundary := compileBoundary(t, statements("aws:RequestTag/install")...)
		del := statementGranting(t, boundary, "ec2:DeleteThing")
		require.NotNil(t, del)
		require.Equal(t, 2, conditionKeys(del))
		require.Nil(t, statementGranting(t, boundary, "ec2:UpdateOther"))
	})

	t.Run("resource tag parent absorbs the child inside the install", func(t *testing.T) {
		boundary := compileBoundary(t, statements("aws:ResourceTag/install")...)
		del := statementGranting(t, boundary, "ec2:DeleteThing")
		require.NotNil(t, del)
		require.Equal(t, 1, conditionKeys(del))
		require.Contains(t, canonicalJSONKey(del["Condition"]), "${MarketplaceInstallId}")
	})
}
