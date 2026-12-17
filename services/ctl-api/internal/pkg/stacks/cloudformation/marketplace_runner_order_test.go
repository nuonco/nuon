package cloudformation

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func nestedStackFixture(dependsOn any, params map[string]any) map[string]any {
	rsrc := map[string]any{
		"Type": "AWS::CloudFormation::Stack",
		"Properties": map[string]any{
			"TemplateURL": "https://example.com/acme.yaml",
			"Parameters":  params,
		},
	}
	if dependsOn != nil {
		rsrc["DependsOn"] = dependsOn
	}
	return rsrc
}

func runnerOutput(name string) map[string]any {
	return map[string]any{"Fn::GetAtt": []any{"RunnerAutoScalingGroup", "Outputs." + name}}
}

func runnerOrderFixture(phoneHomeDependsOn any, extra map[string]any) map[string]any {
	phoneHome := map[string]any{
		"Type": "AWS::CloudFormation::CustomResource",
		"Properties": map[string]any{
			"ServiceToken":        map[string]any{"Fn::GetAtt": []any{"RunnerPhoneHome", "Arn"}},
			"runner_iam_role_arn": runnerOutput("RunnerInstanceRoleARN"),
		},
	}
	if phoneHomeDependsOn != nil {
		phoneHome["DependsOn"] = phoneHomeDependsOn
	}
	resources := map[string]any{
		"VPC": nestedStackFixture(nil, nil),
		"RunnerAutoScalingGroup": nestedStackFixture(nil, map[string]any{
			"SubnetId": map[string]any{"Fn::GetAtt": []any{"VPC", "Outputs.RunnerSubnet"}},
		}),
		"RunnerPhoneHome": phoneHomeFixture(snapshotInstallSentinel),
		"PhoneHomeProps":  phoneHome,
	}
	for id, rsrc := range extra {
		resources[id] = rsrc
	}
	return resources
}

func dependsOn(resources map[string]any, id string) []any {
	return extractAnyList(resources[id].(map[string]any)["DependsOn"])
}

func requireWaitsFor(t *testing.T, resources map[string]any, id string, targets ...string) {
	t.Helper()
	deps := map[string]map[string]bool{}
	for name, raw := range resources {
		deps[name] = map[string]bool{}
		for _, dep := range dependsOn(resources, name) {
			deps[name][dep.(string)] = true
		}
		collectResourceDeps(raw.(map[string]any)["Properties"], resources, deps[name])
	}
	for _, target := range targets {
		require.True(t, dependsOnResource(deps, id, target, map[string]bool{}), "%s must wait for %s", id, target)
	}
}

func TestMarketplaceTemplateStartsRunnerAfterCustomStacks(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Resources": runnerOrderFixture([]any{"AcmeAccess"}, map[string]any{
			"AcmeCluster": nestedStackFixture([]any{"VPC", "RunnerAutoScalingGroup"}, nil),
			"AcmeAccess":  nestedStackFixture([]any{"AcmeCluster"}, nil),
		}),
	})
	require.NoError(t, err)
	out, err := ToMarketplaceTemplate(raw, []MarketplaceIdentity{
		{Sentinel: snapshotInstallSentinel, SecretKey: installIDSecretKey},
	}, nil)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(out, &doc))
	resources := doc["Resources"].(map[string]any)

	require.Equal(t, []any{"AcmeAccess", "AcmeCluster", setupGuardID}, dependsOn(resources, "RunnerAutoScalingGroup"))
	require.Equal(t, []any{"VPC", setupGuardID}, dependsOn(resources, "AcmeCluster"))
	require.Equal(t, []any{"AcmeCluster", setupGuardID}, dependsOn(resources, "AcmeAccess"))
	requireWaitsFor(t, resources, "PhoneHomeProps", "AcmeAccess", "RunnerAutoScalingGroup")
	requireNoDependencyCycle(t, resources)
}

func TestStartRunnerLast(t *testing.T) {
	first := []any{"VPC", "RunnerAutoScalingGroup"}
	conditional := nestedStackFixture(first, nil)
	conditional["Condition"] = "EnableAcme"
	runnerRole := map[string]any{
		"Type":      "AWS::IAM::Role",
		"Condition": "EnableAcmeRole",
		"Properties": map[string]any{"AssumeRolePolicyDocument": map[string]any{"Statement": []any{
			map[string]any{"Principal": map[string]any{"AWS": runnerOutput("RunnerInstanceRoleARN")}},
		}}},
	}

	tests := map[string]struct {
		phoneHome  any
		extra      map[string]any
		runnerDeps []any
		stackDeps  map[string][]any
	}{
		"string DependsOn": {
			phoneHome:  "AcmeOne",
			extra:      map[string]any{"AcmeOne": nestedStackFixture("RunnerAutoScalingGroup", nil)},
			runnerDeps: []any{"AcmeOne"},
			stackDeps:  map[string][]any{"AcmeOne": nil},
		},
		"first stack reads a runner output": {
			phoneHome: []any{"AcmeTwo"},
			extra: map[string]any{
				"AcmeOne": nestedStackFixture(first, map[string]any{"Role": runnerOutput("RunnerInstanceRole")}),
				"AcmeTwo": nestedStackFixture([]any{"AcmeOne"}, nil),
			},
			stackDeps: map[string][]any{"AcmeOne": first, "AcmeTwo": {"AcmeOne"}},
		},
		"later stack reads a runner output": {
			phoneHome: []any{"AcmeThree"},
			extra: map[string]any{
				"AcmeOne":   nestedStackFixture(first, nil),
				"AcmeTwo":   nestedStackFixture([]any{"AcmeOne"}, map[string]any{"Role": map[string]any{"Fn::Sub": "${RunnerAutoScalingGroup.Outputs.RunnerInstanceRole}"}}),
				"AcmeThree": nestedStackFixture([]any{"AcmeTwo"}, nil),
			},
			runnerDeps: []any{"AcmeOne"},
			stackDeps:  map[string][]any{"AcmeOne": {"VPC"}, "AcmeTwo": {"AcmeOne"}, "AcmeThree": {"AcmeTwo"}},
		},
		"stack reads a role that trusts the runner": {
			phoneHome: []any{"AcmeOne"},
			extra: map[string]any{
				"AcmeRole": runnerRole,
				"AcmeOne": nestedStackFixture(first, map[string]any{"Role": map[string]any{"Fn::If": []any{
					"EnableAcmeRole", map[string]any{"Fn::GetAtt": []any{"AcmeRole", "Arn"}}, "",
				}}}),
			},
			stackDeps: map[string][]any{"AcmeOne": first},
		},
		"conditional stack": {
			phoneHome: []any{"AcmeTwo"},
			extra: map[string]any{
				"AcmeOne": conditional,
				"AcmeTwo": nestedStackFixture([]any{"AcmeOne"}, nil),
			},
			stackDeps: map[string][]any{"AcmeOne": first, "AcmeTwo": {"AcmeOne"}},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resources := runnerOrderFixture(tc.phoneHome, tc.extra)
			startRunnerLast(resources)

			require.Equal(t, tc.runnerDeps, dependsOn(resources, "RunnerAutoScalingGroup"))
			for id, want := range tc.stackDeps {
				require.Equal(t, want, dependsOn(resources, id), id)
				requireWaitsFor(t, resources, "PhoneHomeProps", id)
			}
			requireWaitsFor(t, resources, "PhoneHomeProps", "RunnerAutoScalingGroup")
			requireNoDependencyCycle(t, resources)
		})
	}
}

func TestStartRunnerLastLeavesTemplateUnchanged(t *testing.T) {
	localRunner := runnerOrderFixture([]any{"AcmeOne"}, map[string]any{"AcmeOne": nestedStackFixture([]any{"VPC"}, nil)})
	delete(localRunner, "RunnerAutoScalingGroup")

	for name, resources := range map[string]map[string]any{
		"no custom stacks": runnerOrderFixture(nil, nil),
		"no runner stack":  localRunner,
	} {
		t.Run(name, func(t *testing.T) {
			before := mustJSON(t, resources)
			startRunnerLast(resources)
			require.JSONEq(t, string(before), string(mustJSON(t, resources)))
		})
	}
}
