package cloudformation

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

const wideningSentinel = "mpinstall0000000000000000a"

func boundaryAllows(t *testing.T, boundary map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, raw := range boundary["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any) {
		st := raw.(map[string]any)
		if st["Effect"] == "Allow" {
			out = append(out, st)
		}
	}
	return out
}

func boundaryGrants(t *testing.T, boundary map[string]any, action string, resource any) bool {
	t.Helper()
	for _, st := range boundaryAllows(t, boundary) {
		if !actionCoveredByList(action, extractStringList(st["Action"])) {
			continue
		}
		for _, r := range extractAnyList(st["Resource"]) {
			if resourceCovers(r, resource) {
				return true
			}
		}
	}
	return false
}

func compileBoundary(t *testing.T, statements ...any) map[string]any {
	t.Helper()
	return compile(t, map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
		"Role":              roleWithStatements(statements...),
	})[workloadBoundaryID].(map[string]any)
}

func TestBoundaryDeniesBoundaryRemoval(t *testing.T) {
	roles := "arn:aws:iam::*:role/" + wideningSentinel + "-*"
	boundary := compileBoundary(t,
		map[string]any{"Effect": "Allow", "Action": []any{"iam:DeleteRole", "iam:DeleteRolePolicy"}, "Resource": roles},
	)

	for _, st := range boundaryAllows(t, boundary) {
		require.NotContains(t, extractStringList(st["Action"]), "iam:Delete*")
	}

	var removal map[string]any
	for _, raw := range boundary["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any) {
		if st := raw.(map[string]any); st["Sid"] == "DenyBoundaryRemoval" {
			removal = st
		}
	}
	require.NotNil(t, removal)
	require.Equal(t, "Deny", removal["Effect"])
	require.Equal(t, "*", removal["Resource"])
	require.Nil(t, removal["Condition"])
	require.ElementsMatch(t, []string{"iam:DeleteRolePermissionsBoundary", "iam:DeleteUserPermissionsBoundary"}, extractStringList(removal["Action"]))
}

func TestBoundaryDoesNotWidenResourcesOutsideTheInstall(t *testing.T) {
	shared := "arn:aws:s3:::shared-company-data"
	other := "arn:aws:s3:::other-company-data"
	boundary := compileBoundary(t,
		map[string]any{"Effect": "Allow", "Action": []any{"s3:GetObject", "s3:ListBucket"}, "Resource": shared},
		map[string]any{"Effect": "Allow", "Action": "s3:PutObject", "Resource": other},
	)

	require.True(t, boundaryGrants(t, boundary, "s3:GetObject", shared))
	require.True(t, boundaryGrants(t, boundary, "s3:PutObject", other))
	require.False(t, boundaryGrants(t, boundary, "s3:DeleteBucket", shared))
	require.False(t, boundaryGrants(t, boundary, "s3:PutBucketPolicy", shared))
	require.False(t, boundaryGrants(t, boundary, "s3:PutObject", shared))
	require.False(t, boundaryGrants(t, boundary, "s3:GetObject", other))
}

func TestBoundaryWidensOnlyInsideTheInstall(t *testing.T) {
	bucket := "arn:aws:s3:::acme-" + wideningSentinel + "-apps"
	boundary := compileBoundary(t,
		map[string]any{"Effect": "Allow", "Action": []any{"s3:GetObject", "s3:PutObject"}, "Resource": bucket},
	)
	stmts := boundaryAllows(t, boundary)
	var found bool
	for _, st := range stmts {
		if actionCoveredByList("s3:PutObject", extractStringList(st["Action"])) {
			found = true
			encoded, err := json.Marshal(st["Resource"])
			require.NoError(t, err)
			require.Contains(t, string(encoded), "${MarketplaceInstallId}")
		}
	}
	require.True(t, found)
}

func TestBoundaryKeepsConditionedStatementScope(t *testing.T) {
	nodeRole := map[string]any{"Fn::GetAtt": []any{"NodeRole", "Arn"}}
	bucket := "arn:aws:s3:::acme-" + wideningSentinel + "-apps/*"
	encrypted := map[string]any{"StringEquals": map[string]any{"s3:x-amz-server-side-encryption": "aws:kms"}}
	boundary := compileBoundary(t,
		map[string]any{
			"Effect": "Allow", "Action": "iam:PassRole", "Resource": nodeRole,
			"Condition": map[string]any{"StringEquals": map[string]any{"iam:PassedToService": "ec2.amazonaws.com"}},
		},
		map[string]any{"Effect": "Allow", "Action": "s3:PutObject", "Resource": bucket, "Condition": encrypted},
	)

	var passRole, put map[string]any
	for _, st := range boundaryAllows(t, boundary) {
		actions := extractStringList(st["Action"])
		if actionCoveredByList("iam:PassRole", actions) {
			passRole = st
		}
		if actionCoveredByList("s3:PutObject", actions) {
			put = st
		}
	}
	require.NotNil(t, passRole)
	require.Equal(t, nodeRole, passRole["Resource"])
	require.NotNil(t, passRole["Condition"])
	require.NotNil(t, put)
	require.Equal(t, encrypted, put["Condition"])
}

func TestBoundaryNeverFoldsGet(t *testing.T) {
	boundary := compileBoundary(t,
		map[string]any{"Effect": "Allow", "Action": []any{"secretsmanager:GetRandomPassword", "secretsmanager:GetResourcePolicy"}, "Resource": "*"},
		map[string]any{"Effect": "Allow", "Action": []any{"s3:GetBucketLocation", "s3:GetBucketTagging"}, "Resource": "arn:aws:s3:::*"},
	)
	require.False(t, boundaryGrants(t, boundary, "secretsmanager:GetSecretValue", "*"))
	require.False(t, boundaryGrants(t, boundary, "s3:GetObject", "arn:aws:s3:::*"))
	require.True(t, boundaryGrants(t, boundary, "secretsmanager:GetRandomPassword", "*"))
}

func TestBoundaryKeepsDeploymentSecretOut(t *testing.T) {
	boundary := compileBoundary(t,
		map[string]any{"Effect": "Allow", "Action": "s3:ListAllMyBuckets", "Resource": "*"},
	)
	encoded, err := json.Marshal(boundary)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "secretsmanager")
	require.NotContains(t, string(encoded), MarketplaceSecretParam)

	resources := compile(t, map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
		"Role":              roleWithStatements(map[string]any{"Effect": "Allow", "Action": "s3:ListAllMyBuckets", "Resource": "*"}),
	})
	guard := resources[setupGuardRoleID].(map[string]any)["Properties"].(map[string]any)
	require.NotContains(t, guard, "PermissionsBoundary")
	role := resources["Role"].(map[string]any)["Properties"].(map[string]any)
	require.Equal(t, map[string]any{"Ref": workloadBoundaryID}, role["PermissionsBoundary"])
}

func TestSplitARNKeepsSubstitutionsWhole(t *testing.T) {
	arn := "arn:${AWS::Partition}:ec2:${AWS::Region}:${AWS::AccountId}:instance/*"
	require.Equal(t, []string{"arn", "${AWS::Partition}", "ec2", "${AWS::Region}", "${AWS::AccountId}", "instance/*"}, splitARN(arn, 6))
	require.False(t, isNamedResource(map[string]any{"Fn::Sub": arn}))
	require.Equal(t, "ec2", arnServiceOf(map[string]any{"Fn::Sub": arn}))

	roles := []any{
		map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::${AWS::AccountId}:role/${AWS::StackName}-a"},
		map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::${AWS::AccountId}:role/${AWS::StackName}-b"},
	}
	collapsed := collapseInstallResources(roles)
	require.Equal(t, []any{map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::${AWS::AccountId}:role/*${AWS::StackName}*"}}, collapsed)
}

func TestBoundaryIsDeterministic(t *testing.T) {
	install := map[string]any{"aws:ResourceTag/install.nuon.co/id": wideningSentinel}
	statements := []any{
		map[string]any{"Effect": "Allow", "Action": []any{"ec2:CreateThing", "ec2:DeleteThing"}, "Resource": "*", "Condition": map[string]any{"StringEquals": install}},
		map[string]any{"Effect": "Allow", "Action": []any{"ec2:CreateThing", "ec2:DeleteThing"}, "Resource": "*", "Condition": map[string]any{"StringEquals": map[string]any{"aws:RequestTag/install.nuon.co/id": wideningSentinel}}},
		map[string]any{"Effect": "Allow", "Action": "ec2:UpdateThing", "Resource": "*", "Condition": map[string]any{"StringEquals": map[string]any{
			"aws:ResourceTag/install.nuon.co/id": wideningSentinel,
			"aws:RequestTag/install.nuon.co/id":  wideningSentinel,
			"aws:ResourceTag/component":          "api",
		}}},
	}
	first, err := json.Marshal(compileBoundary(t, statements...))
	require.NoError(t, err)
	for i := 0; i < 100; i++ {
		next, err := json.Marshal(compileBoundary(t, statements...))
		require.NoError(t, err)
		require.Equal(t, string(first), string(next))
	}
}

func TestBoundaryRejectsUnboundablePolicies(t *testing.T) {
	compileErr := func(resources map[string]any) error {
		raw, err := json.Marshal(map[string]any{"Resources": resources})
		require.NoError(t, err)
		_, err = ToMarketplaceTemplate(raw, []MarketplaceIdentity{{Sentinel: wideningSentinel, SecretKey: "install_id"}}, nil)
		return err
	}

	t.Run("not action", func(t *testing.T) {
		err := compileErr(map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
			"Role":              roleWithStatements(map[string]any{"Effect": "Allow", "NotAction": "iam:*", "Resource": "*"}),
		})
		require.ErrorContains(t, err, "NotAction")
	})

	t.Run("boundary with denies", func(t *testing.T) {
		role := roleWithStatements(map[string]any{"Effect": "Allow", "Action": "s3:ListAllMyBuckets", "Resource": "*"})
		role["Properties"].(map[string]any)["PermissionsBoundary"] = map[string]any{"Ref": "VendorBoundary"}
		err := compileErr(map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
			"Role":              role,
			"VendorBoundary": map[string]any{
				"Type": "AWS::IAM::ManagedPolicy",
				"Properties": map[string]any{"PolicyDocument": map[string]any{
					"Version": "2012-10-17",
					"Statement": []any{
						map[string]any{"Effect": "Allow", "Action": "*", "Resource": "*"},
						map[string]any{"Effect": "Deny", "Action": "iam:*", "Resource": "*"},
					},
				}},
			},
		})
		require.ErrorContains(t, err, "VendorBoundary has Deny statements")
	})

	t.Run("managed policy from a parameter", func(t *testing.T) {
		role := roleWithStatements(map[string]any{"Effect": "Allow", "Action": "s3:ListAllMyBuckets", "Resource": "*"})
		role["Properties"].(map[string]any)["ManagedPolicyArns"] = []any{map[string]any{"Ref": "ExtraPolicyArn"}}
		err := compileErr(map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
			"Role":              role,
		})
		require.ErrorContains(t, err, "ExtraPolicyArn")
	})

	t.Run("known managed policy through Fn::Sub", func(t *testing.T) {
		role := roleWithStatements(map[string]any{"Effect": "Allow", "Action": "s3:ListAllMyBuckets", "Resource": "*"})
		role["Properties"].(map[string]any)["ManagedPolicyArns"] = []any{
			map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"},
		}
		require.NoError(t, compileErr(map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
			"Role":              role,
		}))
	})

	const basicExecution = "arn:${AWS::Partition}:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"
	managedPolicyForms := map[string]struct {
		arn     any
		wantErr string
	}{
		"Fn::Sub list without variables": {
			arn: map[string]any{"Fn::Sub": []any{basicExecution, map[string]any{}}},
		},
		"Fn::Sub list with unrelated variables": {
			arn: map[string]any{"Fn::Sub": []any{basicExecution, map[string]any{"Unused": "x"}}},
		},
		"Fn::Sub list with a variable in the ARN": {
			arn:     map[string]any{"Fn::Sub": []any{"arn:${AWS::Partition}:iam::aws:policy/service-role/${PolicyName}", map[string]any{"PolicyName": "AWSLambdaBasicExecutionRole"}}},
			wantErr: "cannot be bounded",
		},
		"Fn::Sub list with an unknown policy": {
			arn:     map[string]any{"Fn::Sub": []any{"arn:${AWS::Partition}:iam::aws:policy/AdministratorAccess", map[string]any{}}},
			wantErr: "AdministratorAccess",
		},
		"Fn::Join with the partition": {
			arn: map[string]any{"Fn::Join": []any{"", []any{"arn:", map[string]any{"Ref": "AWS::Partition"}, ":iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"}}},
		},
		"Fn::Join with another reference": {
			arn:     map[string]any{"Fn::Join": []any{"", []any{"arn:aws:iam::aws:policy/service-role/", map[string]any{"Ref": "PolicyName"}}}},
			wantErr: "cannot be bounded",
		},
		"Fn::Join with an unknown policy": {
			arn:     map[string]any{"Fn::Join": []any{"", []any{"arn:", map[string]any{"Ref": "AWS::Partition"}, ":iam::aws:policy/PowerUserAccess"}}},
			wantErr: "PowerUserAccess",
		},
	}
	for name, tc := range managedPolicyForms {
		t.Run(name, func(t *testing.T) {
			role := roleWithStatements(map[string]any{"Effect": "Allow", "Action": "s3:ListAllMyBuckets", "Resource": "*"})
			role["Properties"].(map[string]any)["ManagedPolicyArns"] = []any{tc.arn}
			err := compileErr(map[string]any{
				"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
				"Role":              role,
			})
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestWorstCaseLengthRendersIntrinsics(t *testing.T) {
	policy := map[string]any{"Properties": map[string]any{"PolicyDocument": map[string]any{
		"Statement": []any{map[string]any{
			"Effect": "Allow", "Action": "iam:PassRole",
			"Resource": []any{
				map[string]any{"Fn::GetAtt": []any{"NodeRole", "Arn"}},
				map[string]any{"Fn::Join": []any{"", []any{"arn:aws:s3:::", map[string]any{"Ref": "Bucket"}}}},
			},
		}},
	}}}
	n, err := renderedPolicyDocumentLength(policy)
	require.NoError(t, err)
	require.Greater(t, n, worstCaseIntrinsicLen+len("arn:aws:s3:::")+63)
}
