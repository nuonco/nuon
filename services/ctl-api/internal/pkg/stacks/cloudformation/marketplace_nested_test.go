package cloudformation

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateMarketplaceCustomNestedTemplate(t *testing.T) {
	cases := map[string]struct {
		template string
		wantErr  string
	}{
		"plain resources": {template: `
Resources:
  Bucket:
    Type: AWS::S3::Bucket
    Properties:
      BucketName: !Sub ${NuonInstallID}-data
  Profile:
    Type: AWS::IAM::InstanceProfile
    Properties:
      Roles: [!Ref ExistingRole]
`},
		"json": {template: `{"Resources": {"Bucket": {"Type": "AWS::S3::Bucket"}}}`},
		"service role": {template: `
Resources:
  Operator:
    Type: AWS::IAM::Role
    Properties:
      RoleName: !Sub "${NuonInstallID}-egress"
      AssumeRolePolicyDocument:
        Statement:
          - Effect: Allow
            Principal: {Service: network-connectors.lambda.amazonaws.com}
            Action: sts:AssumeRole
      ManagedPolicyArns:
        - !Sub "arn:${AWS::Partition}:iam::aws:policy/AWSLambdaNetworkConnectorOperatorPolicy"
`},
		"service role not named after the install": {template: `
Resources:
  Operator:
    Type: AWS::IAM::Role
    Properties:
      RoleName: acme-egress
      AssumeRolePolicyDocument:
        Statement:
          - Effect: Allow
            Principal: {Service: network-connectors.lambda.amazonaws.com}
            Action: sts:AssumeRole
      ManagedPolicyArns:
        - !Sub "arn:${AWS::Partition}:iam::aws:policy/AWSLambdaNetworkConnectorOperatorPolicy"
`, wantErr: `is not named after the install ID`},
		"service role for another service": {template: `
Resources:
  Operator:
    Type: AWS::IAM::Role
    Properties:
      RoleName: !Sub "${NuonInstallID}-egress"
      AssumeRolePolicyDocument:
        Statement:
          - Effect: Allow
            Principal: {Service: lambda.amazonaws.com}
            Action: sts:AssumeRole
      ManagedPolicyArns:
        - !Sub "arn:${AWS::Partition}:iam::aws:policy/AWSLambdaNetworkConnectorOperatorPolicy"
`, wantErr: `declares IAM resource "Operator"`},
		"service role an account can assume": {template: `
Resources:
  Operator:
    Type: AWS::IAM::Role
    Properties:
      RoleName: !Sub "${NuonInstallID}-egress"
      AssumeRolePolicyDocument:
        Statement:
          - Effect: Allow
            Principal: {Service: network-connectors.lambda.amazonaws.com, AWS: "111122223333"}
            Action: sts:AssumeRole
      ManagedPolicyArns:
        - !Sub "arn:${AWS::Partition}:iam::aws:policy/AWSLambdaNetworkConnectorOperatorPolicy"
`, wantErr: `declares IAM resource "Operator"`},
		"service role with another policy": {template: `
Resources:
  Operator:
    Type: AWS::IAM::Role
    Properties:
      RoleName: !Sub "${NuonInstallID}-egress"
      AssumeRolePolicyDocument:
        Statement:
          - Effect: Allow
            Principal: {Service: network-connectors.lambda.amazonaws.com}
            Action: sts:AssumeRole
      ManagedPolicyArns:
        - !Sub "arn:${AWS::Partition}:iam::aws:policy/AdministratorAccess"
`, wantErr: `declares IAM resource "Operator"`},
		"service role with an inline policy": {template: `
Resources:
  Operator:
    Type: AWS::IAM::Role
    Properties:
      RoleName: !Sub "${NuonInstallID}-egress"
      AssumeRolePolicyDocument:
        Statement:
          - Effect: Allow
            Principal: {Service: network-connectors.lambda.amazonaws.com}
            Action: sts:AssumeRole
      ManagedPolicyArns:
        - !Sub "arn:${AWS::Partition}:iam::aws:policy/AWSLambdaNetworkConnectorOperatorPolicy"
      Policies: [{PolicyName: x, PolicyDocument: {}}]
`, wantErr: `declares IAM resource "Operator"`},
		"role with short-form intrinsics": {template: `
Resources:
  Escape:
    Type: AWS::IAM::Role
    Properties:
      RoleName: !Sub ${NuonInstallID}-escape
      AssumeRolePolicyDocument: !GetAtt Other.Document
`, wantErr: `declares IAM resource "Escape" (AWS::IAM::Role)`},
		"role in json": {
			template: `{"Resources": {"Escape": {"Type": "AWS::IAM::Role", "Properties": {"RoleName": {"Fn::Sub": "${NuonInstallID}-escape"}}}}}`,
			wantErr:  "move it to the app's roles config",
		},
		"inline policy on an existing role": {template: `
Resources:
  Widen:
    Type: AWS::IAM::RolePolicy
`, wantErr: "AWS::IAM::RolePolicy"},
		"policy":         {template: "Resources:\n  P:\n    Type: AWS::IAM::Policy\n", wantErr: "AWS::IAM::Policy"},
		"managed policy": {template: "Resources:\n  P:\n    Type: AWS::IAM::ManagedPolicy\n", wantErr: "AWS::IAM::ManagedPolicy"},
		"user":           {template: "Resources:\n  U:\n    Type: AWS::IAM::User\n", wantErr: "AWS::IAM::User"},
		"group":          {template: "Resources:\n  G:\n    Type: AWS::IAM::Group\n", wantErr: "AWS::IAM::Group"},
		"nested stack": {
			template: "Resources:\n  Inner:\n    Type: AWS::CloudFormation::Stack\n",
			wantErr:  "only check one level of nested stacks",
		},
		"serverless function": {
			template: "Resources:\n  Fn:\n    Type: AWS::Serverless::Function\n",
			wantErr:  "AWS::Serverless::Function",
		},
		"transform": {
			template: "Transform: AWS::Serverless-2016-10-31\nResources:\n  B:\n    Type: AWS::S3::Bucket\n",
			wantErr:  "uses a transform",
		},
		"include transform": {template: `
Resources:
  B:
    Type: AWS::S3::Bucket
  Fn::Transform:
    Name: AWS::Include
    Parameters:
      Location: s3://acme/snippet.yaml
`, wantErr: "Fn::Transform"},
		"short-form include transform": {template: `
Resources:
  B:
    Type: AWS::S3::Bucket
    Properties: !Transform {Name: AWS::Include, Parameters: {Location: s3://acme/props.yaml}}
`, wantErr: "Fn::Transform"},
		"type hidden behind a merge key": {template: `
Base: &iam
  Type: AWS::IAM::Role
Resources:
  Escape:
    <<: *iam
    Properties: {}
`, wantErr: "AWS::IAM::Role"},
		"type behind an alias": {template: `
Metadata:
  T: &t AWS::IAM::Role
Resources:
  Escape:
    Type: *t
`, wantErr: "AWS::IAM::Role"},
		"duplicate resource": {template: `
Resources:
  Res:
    Type: AWS::S3::Bucket
  Res:
    Type: AWS::IAM::Role
`, wantErr: "duplicate key"},
		"unparseable":       {template: "Resources: [", wantErr: "parse nested template"},
		"no resources":      {template: "Parameters: {}", wantErr: "no Resources section"},
		"non-literal type":  {template: "Resources:\n  R:\n    Type: !Ref T\n", wantErr: "no literal Type"},
		"not a mapping doc": {template: "- a\n- b\n", wantErr: "not a CloudFormation template"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := ValidateMarketplaceCustomNestedTemplate("custom-acme.yaml", []byte(tc.template), []string{"NuonInstallID"})
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

const runnerTemplateUnnamedRole = `
Parameters:
  InstallId: {Type: String}
  RunnerId: {Type: String}
Resources:
  RunnerInstanceProfile:
    Type: AWS::IAM::InstanceProfile
    Properties:
      InstanceProfileName: !Sub ${AWS::StackName}--runner-profile
      Roles: [!Ref RunnerInstanceRole]
  RunnerInstanceRole:
    Type: AWS::IAM::Role
    Properties:
      AssumeRolePolicyDocument: {}
  RunnerInstanceRoleSelfLifecyclePolicy:
    Type: AWS::IAM::Policy
    Properties:
      PolicyName: !Sub ${RunnerId}-runner-self-lifecycle
      Roles: [!Ref RunnerInstanceRole]
`

const runnerTemplateNamedRole = `
Parameters:
  InstallId: {Type: String}
  RunnerId: {Type: String}
Resources:
  RunnerInstanceRole:
    Type: AWS::IAM::Role
    Properties:
      RoleName:
        Fn::Sub: ${RunnerId}-runner-instance
      AssumeRolePolicyDocument: {}
  RunnerInstanceRoleSelfLifecyclePolicy:
    Type: AWS::IAM::Policy
    Properties:
      PolicyName: !Sub ${RunnerId}-runner-self-lifecycle
      Roles: [!Ref RunnerInstanceRole]
`

const byoVPCTemplate = `
Parameters:
  NuonInstallID: {Type: String}
Resources:
  SubnetValidatorRole:
    Type: AWS::IAM::Role
    Properties:
      RoleName: !Sub ${NuonInstallID}-subnet-validator-role
`

func TestValidateMarketplaceNuonNestedTemplate(t *testing.T) {
	runnerParams := []string{"InstallId", "RunnerId"}
	vpcParams := []string{"NuonInstallID"}
	role := func(props string) string {
		return "Resources:\n  R:\n    Type: AWS::IAM::Role\n    Properties:\n" + props
	}
	const unnamedRunner = `runner nested template "nested.yaml" leaves role "RunnerInstanceRole" unnamed, so a buyer who renames the stack cannot launch it: use runner template v0.7.1 or later (runner_nested_template_url = https://nuon-artifacts.s3.us-west-2.amazonaws.com/aws-cloudformation-templates/v0.7.1/runner/asg/stack.yaml)`
	cases := map[string]struct {
		kind     NestedTemplateKind
		template string
		params   []string
		wantErr  string
	}{
		"runner template without a role name": {kind: NestedTemplateRunner, template: runnerTemplateUnnamedRole, params: runnerParams, wantErr: unnamedRunner},
		"runner template with a role name":    {kind: NestedTemplateRunner, template: runnerTemplateNamedRole, params: runnerParams},
		"runner no value":                     {kind: NestedTemplateRunner, template: role("      RoleName: !Ref AWS::NoValue\n"), params: runnerParams, wantErr: `leaves role "R" unnamed`},
		"runner no value long form":           {kind: NestedTemplateRunner, template: role("      RoleName:\n        Ref: AWS::NoValue\n"), params: runnerParams, wantErr: "use runner template v0.7.1 or later"},
		"runner without role resources":       {kind: NestedTemplateRunner, template: "Resources:\n  ASG:\n    Type: AWS::AutoScaling::AutoScalingGroup\n", params: runnerParams},
		"byo vpc template":                    {kind: NestedTemplateVPC, template: byoVPCTemplate, params: vpcParams},
		"vpc template without roles":          {kind: NestedTemplateVPC, template: "Resources:\n  VPC:\n    Type: AWS::EC2::VPC\n", params: vpcParams},
		"vpc unnamed role":                    {kind: NestedTemplateVPC, template: role(""), params: vpcParams, wantErr: `vpc nested template "nested.yaml" leaves role "R" unnamed, so a buyer who renames the stack cannot launch it: set RoleName to !Sub ${NuonInstallID}-<name>`},
		"vpc no value":                        {kind: NestedTemplateVPC, template: role("      RoleName: !Ref AWS::NoValue\n"), params: vpcParams, wantErr: `leaves role "R" unnamed`},
		"ref":                                 {kind: NestedTemplateRunner, template: role("      RoleName: !Ref RunnerId\n"), params: runnerParams, wantErr: "must be named with one of the suffixes"},
		"sub list":                            {kind: NestedTemplateRunner, template: role("      RoleName: !Sub ['${InstallId}-${S}', {S: runner-instance}]\n"), params: runnerParams, wantErr: "must be named with one of the suffixes"},
		"sub list protected":                  {kind: NestedTemplateRunner, template: role("      RoleName: !Sub ['${InstallId}-runner-instance', {S: x}]\n"), params: runnerParams},
		"join":                                {kind: NestedTemplateRunner, template: role("      RoleName: !Join ['-', [!Ref InstallId, runner-instance]]\n"), params: runnerParams, wantErr: "must be named with one of the suffixes"},
		"join protected":                      {kind: NestedTemplateRunner, template: role("      RoleName: !Join ['', [!Ref InstallId, '-subnet-validator-role']]\n"), params: runnerParams},
		"unprotected suffix":                  {kind: NestedTemplateVPC, template: role("      RoleName: !Sub ${NuonInstallID}-other-role\n"), params: vpcParams, wantErr: "must be named with one of the suffixes -runner-instance, -subnet-validator-role"},
		"shadowed parameter":                  {kind: NestedTemplateRunner, template: role("      RoleName: !Sub ['${InstallId}-x', {InstallId: acme}]\n"), params: runnerParams, wantErr: "not named after the install or runner ID"},
		"literal":                             {kind: NestedTemplateRunner, template: role("      RoleName: acme-break-glass\n"), params: runnerParams, wantErr: "not named after the install or runner ID"},
		"stack name":                          {kind: NestedTemplateRunner, template: role("      RoleName: !Sub ${AWS::StackName}-x\n"), params: runnerParams, wantErr: "${InstallId}-<name> or !Sub ${RunnerId}-<name>"},
		"other parameter":                     {kind: NestedTemplateRunner, template: role("      RoleName: !Sub ${Prefix}-x\n"), params: runnerParams, wantErr: "not named after"},
		"no identity parameters":              {kind: NestedTemplateVPC, template: byoVPCTemplate, wantErr: "pass the install ID to the nested template"},
		"path":                                {kind: NestedTemplateRunner, template: role("      RoleName: !Sub ${InstallId}-runner-instance\n      Path: /inl/\n"), params: runnerParams, wantErr: "sets Path"},
		"root path":                           {kind: NestedTemplateRunner, template: role("      RoleName: !Sub ${InstallId}-runner-instance\n      Path: /\n"), params: runnerParams},
		"nested stack":                        {kind: NestedTemplateRunner, template: "Resources:\n  S:\n    Type: AWS::CloudFormation::Stack\n", params: runnerParams, wantErr: "one level of nested stacks"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := ValidateMarketplaceNuonNestedTemplate(tc.kind, "nested.yaml", []byte(tc.template), tc.params)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestNestedStackIdentityParameters(t *testing.T) {
	const runnerSentinel = "mprunner00000000000000000a"
	raw, err := json.Marshal(map[string]any{"Resources": map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(wideningSentinel),
		"RunnerAutoScalingGroup": map[string]any{
			"Type": "AWS::CloudFormation::Stack",
			"Properties": map[string]any{
				"TemplateURL": "https://example.com/runner.yaml",
				"Parameters": map[string]any{
					"InstallId":    wideningSentinel,
					"RunnerId":     runnerSentinel,
					"Name":         "acme-" + wideningSentinel,
					"Prefixed":     wideningSentinel + "-x",
					"InstanceType": "t3.medium",
				},
			},
		},
	}})
	require.NoError(t, err)
	out, err := ToMarketplaceTemplate(raw, []MarketplaceIdentity{
		{Sentinel: wideningSentinel, SecretKey: "install_id"},
		{Sentinel: runnerSentinel, SecretKey: "runner_id"},
	}, nil)
	require.NoError(t, err)

	got, err := NestedStackIdentityParameters(out)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"RunnerAutoScalingGroup": {"InstallId", "RunnerId"}}, got)
}
