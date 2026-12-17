package cloudformation

import (
	"fmt"
	"strings"
)

// Several stacks in one buyer account can be launched from the same deployment secret,
// which Marketplace overwrites for each new install. CloudFormation resolves dynamic
// references again on every update, rollback and delete, so a stack that resolved the
// shared secret could act on another stack's install. IdentitySnapshot copies the secret
// into one owned by this stack when the stack is created, and every identity reference
// resolves that copy instead.
const (
	identitySnapshotID         = "IdentitySnapshot"
	identitySnapshotFunctionID = "IdentitySnapshotFunction"
	identitySnapshotRoleID     = "IdentitySnapshotRole"
	identitySnapshotSecretAttr = "SecretArn"
)

// The name stays under nuon-setup-guard-* so the Quick Launch role may create it and the
// workload boundary denies changes to it, and fits the 64-character Lambda and role limits.
const identitySnapshotName = setupGuardName + "-identity"

// The copy is named nuon/<install ID>/... because the Quick Launch role resolves dynamic
// references and may only read secrets under nuon/inl*.
const identitySnapshotSecretPattern = "nuon/*/stack-identity-${StackGuid}"

func identitySecretARN() map[string]any {
	return map[string]any{"Fn::GetAtt": []any{identitySnapshotID, identitySnapshotSecretAttr}}
}

func identitySecretRef(secretKey string) map[string]any {
	return map[string]any{
		"Fn::Sub": fmt.Sprintf("{{resolve:secretsmanager:${%s.%s}:SecretString:%s}}", identitySnapshotID, identitySnapshotSecretAttr, secretKey),
	}
}

// Only Create reads the shared secret. Update and Delete act on the copy named by the
// physical ID, so a later write to the shared secret never reaches this stack.
const identitySnapshotCode = `import json
import os
import re

import boto3
import cfnresponse

INSTALL_ID = re.compile(r"^inl[a-z0-9]{1,61}$")
MISMATCH = (
    "The AWS Marketplace deployment parameters now belong to install %s, not to the install "
    "this stack runs. Contact support with your AWS account ID before updating this stack."
)


def stack_guid(event):
    return event["StackId"].split("/")[2]


def owned(event, arn):
    return arn.startswith("arn:") and ":secret:nuon/" in arn and ("/stack-identity-%s-" % stack_guid(event)) in arn


def copy_name(event, install_id):
    return "nuon/%s/stack-identity-%s" % (install_id, stack_guid(event))


def owned_name(event, name):
    parts = name.split("/")
    return len(parts) == 3 and INSTALL_ID.match(parts[1]) is not None and name == copy_name(event, parts[1])


def check_owner(event, install_id):
    try:
        res = boto3.client("cloudformation").describe_stack_resource(
            StackName=event["StackId"], LogicalResourceId="RunnerPhoneHomeRole"
        )
    except Exception as e:
        if getattr(e, "response", {}).get("Error", {}).get("Code") == "ValidationError":
            return
        raise
    current = res["StackResourceDetail"].get("PhysicalResourceId", "")
    if current and current != install_id + "-phone-home":
        raise ValueError(MISMATCH % install_id)


def read_shared():
    shared = boto3.client("secretsmanager", region_name=os.environ["NUON_SECRET_REGION"])
    raw = shared.get_secret_value(SecretId=os.environ["NUON_SECRET_ARN"])["SecretString"]
    install_id = json.loads(raw).get("install_id", "")
    if not INSTALL_ID.match(install_id):
        raise ValueError("the deployment parameters have no install ID")
    return install_id, raw


def create(event, name, install_id, raw):
    sm = boto3.client("secretsmanager")
    try:
        return sm.create_secret(
            Name=name,
            SecretString=raw,
            Description="Deployment parameters of stack " + event["StackId"],
            Tags=[{"Key": "__INSTALL_TAG_KEY__", "Value": install_id}],
        )["ARN"]
    except sm.exceptions.ResourceExistsException:
        arn = sm.describe_secret(SecretId=name)["ARN"]
        sm.put_secret_value(SecretId=arn, SecretString=raw)
        return arn


def delete(arn):
    sm = boto3.client("secretsmanager")
    try:
        sm.delete_secret(SecretId=arn, ForceDeleteWithoutRecovery=True)
    except sm.exceptions.ResourceNotFoundException:
        pass


def handler(event, context):
    physical = event.get("PhysicalResourceId", "")
    try:
        req_type = event["RequestType"]
        if req_type == "Delete":
            if owned(event, physical) or owned_name(event, physical):
                delete(physical)
            cfnresponse.send(event, context, cfnresponse.SUCCESS, {}, physical)
            return
        if req_type == "Create":
            install_id, raw = read_shared()
            check_owner(event, install_id)
            # A failed create reports the copy's name, so the rollback Delete can remove a copy
            # that already holds the phone-home token.
            physical = copy_name(event, install_id)
            physical = create(event, physical, install_id, raw)
        elif not owned(event, physical):
            raise ValueError("this stack has no copy of its deployment parameters")
        cfnresponse.send(event, context, cfnresponse.SUCCESS, {"SecretArn": physical}, physical)
    except Exception as e:
        reason = "Could not copy the deployment parameters: %s" % e
        cfnresponse.send(event, context, cfnresponse.FAILED, {}, physical or "stack-identity", reason=reason)
`

func addIdentitySnapshot(resources map[string]any, installTagKey string) error {
	for _, id := range []string{identitySnapshotID, identitySnapshotFunctionID, identitySnapshotRoleID} {
		if _, exists := resources[id]; exists {
			return fmt.Errorf("template already defines %s", id)
		}
	}
	if installTagKey == "" {
		installTagKey = InstallTagKey("")
	}
	snapshotCode := strings.ReplaceAll(identitySnapshotCode, "__INSTALL_TAG_KEY__", installTagKey)

	resources[identitySnapshotRoleID] = map[string]any{
		"Type": "AWS::IAM::Role",
		"Properties": map[string]any{
			"RoleName": stackGUIDSub(identitySnapshotName),
			"AssumeRolePolicyDocument": map[string]any{
				"Version": "2012-10-17",
				"Statement": []any{
					map[string]any{
						"Effect":    "Allow",
						"Principal": map[string]any{"Service": "lambda.amazonaws.com"},
						"Action":    "sts:AssumeRole",
					},
				},
			},
			"Policies": []any{
				map[string]any{
					"PolicyName": "SnapshotDeploymentParameters",
					"PolicyDocument": map[string]any{
						"Version": "2012-10-17",
						"Statement": []any{
							map[string]any{
								"Effect":   "Allow",
								"Action":   "secretsmanager:GetSecretValue",
								"Resource": map[string]any{"Ref": MarketplaceSecretParam},
							},
							map[string]any{
								"Effect": "Allow",
								"Action": []string{
									"secretsmanager:CreateSecret", "secretsmanager:DeleteSecret", "secretsmanager:DescribeSecret",
									"secretsmanager:PutSecretValue", "secretsmanager:TagResource",
								},
								"Resource": stackGUIDSub("arn:${AWS::Partition}:secretsmanager:${AWS::Region}:${AWS::AccountId}:secret:" + identitySnapshotSecretPattern + "-*"),
							},
							map[string]any{
								"Effect":   "Allow",
								"Action":   "cloudformation:DescribeStackResource",
								"Resource": map[string]any{"Ref": "AWS::StackId"},
							},
							map[string]any{
								"Effect":   "Allow",
								"Action":   []string{"logs:CreateLogGroup", "logs:CreateLogStream", "logs:PutLogEvents"},
								"Resource": stackGUIDSub("arn:${AWS::Partition}:logs:${AWS::Region}:${AWS::AccountId}:log-group:/aws/lambda/" + identitySnapshotName + ":*"),
							},
						},
					},
				},
			},
		},
	}
	resources[identitySnapshotFunctionID] = map[string]any{
		"Type": "AWS::Lambda::Function",
		"Properties": map[string]any{
			"FunctionName": stackGUIDSub(identitySnapshotName),
			"Runtime":      "python3.12",
			"Handler":      "index.handler",
			"Timeout":      60,
			"Role":         map[string]any{"Fn::GetAtt": []any{identitySnapshotRoleID, "Arn"}},
			"Code":         map[string]any{"ZipFile": snapshotCode},
			"Environment": map[string]any{
				"Variables": map[string]any{
					"NUON_SECRET_ARN":    map[string]any{"Ref": MarketplaceSecretParam},
					"NUON_SECRET_REGION": secretRegion(),
				},
			},
		},
	}
	resources[identitySnapshotID] = map[string]any{
		"Type": "Custom::StackIdentity",
		"Properties": map[string]any{
			"ServiceToken": map[string]any{"Fn::GetAtt": []any{identitySnapshotFunctionID, "Arn"}},
		},
	}
	return nil
}
