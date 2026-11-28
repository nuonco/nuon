# AWS vendor-owned install stack (example)

An example vendor-owned CloudFormation Install Stack template. It lives in your own S3 bucket and Nuon never renders, copies, or uploads it. For installs with a Cloud Connection, ctl-api writes each role's IAM policy document to SSM Parameter Store in the install's account, then calls `CreateStack` or `UpdateStack` with your template URL and the computed parameters.

## Files

- `install-stack.yaml` — the vendor-owned install stack template. Declares every Nuon parameter, builds the VPC and runner ASG as nested stacks, provisions operation and role-slot IAM roles with SSM-backed inline policies, provisions auto-generated secret slots, and runs a phone-home custom resource backed by an inline Lambda.
- `ssm-policy-spike.yaml` — a tiny standalone template for verifying the SSM dynamic reference pattern used by `install-stack.yaml` before you adopt it.

## Upload the template to your own bucket

```bash
aws s3 cp install-stack.yaml s3://acme-templates/nuon/install-stack.yaml
```

CloudFormation and ctl-api both read the template with the Cloud Connection role, so the bucket does not need to be public. Grant that role `s3:GetObject` on the object.

## `stack.toml` snippet

```toml
[stack]
type = "aws-cloudformation"
name = "acme-{{.nuon.install.id}}"
description = "Acme Install Stack"
template_url = "https://acme-templates.s3.us-east-1.amazonaws.com/nuon/install-stack.yaml"

[stack.parameters]
# any vendor-defined parameter your template declares, rendered against install state
# MyCustomParam = "{{ .nuon.install.inputs.my_input }}"
```

`template_url` requires stack type `aws-cloudformation`, must be an `https` S3 URL, and `custom_nested_stacks` must be empty. A vendor parameter name that collides with a Nuon-reserved parameter name is a configuration error.

## Parameter contract summary

ctl-api only sends parameters your template declares, filtered against `GetTemplateSummary` at create time, so you may omit any of these.

Core: `InstallId`, `RunnerId`, `RunnerApiUrl`, `RunnerApiToken` (NoEcho), `RunnerInstanceType`, `RunnerInitScriptUrl`, `RunnerEnvVars`, `PhoneHomeUrl`, `NuonSupportRoleArns` (CommaDelimitedList, empty when none).

Operation roles, for each of Provision, Maintenance, Deprovision: `<Op>PolicyVersion` (empty means no inline policy, backed by SSM parameter `/nuon/<install_id>/roles/<op lowercase>`) and `<Op>ManagedPolicyArns` (CommaDelimitedList, empty when none).

Break-glass and custom role slots, 5 slots numbered 1 through 5: `Role<N>Name` (empty means the slot is unused), `Role<N>Type` (`break_glass` or `custom`), `Role<N>PolicyVersion` (backed by SSM parameter `/nuon/<install_id>/roles/<N>`), `Role<N>ManagedPolicyArns`.

Auto-generated secret slots, 5 slots numbered 1 through 5: `Secret<N>Name` (empty means the slot is unused).

`VpcTemplateUrl` and `RunnerTemplateUrl` are template-declared parameters in this example, not part of the Nuon contract. They default to the same nested templates Nuon uses today, so you only need to override them once you have your own copies.

## Run the SSM policy spike

This verifies three things about `AWS::IAM::RolePolicy` with an SSM dynamic reference: it accepts the reference, a version bump updates the policy, and an empty version skips the policy via a `Condition`.

1. Put an initial policy document at version 1.

```bash
aws ssm put-parameter \
  --name /nuon/spike-install/roles/provision \
  --type String \
  --tier Intelligent-Tiering \
  --value '{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:ListAllMyBuckets","Resource":"*"}]}'
```

2. Deploy the spike with that version pinned.

```bash
aws cloudformation deploy \
  --stack-name ssm-policy-spike \
  --template-file ssm-policy-spike.yaml \
  --capabilities CAPABILITY_NAMED_IAM \
  --parameter-overrides InstallId=spike-install ProvisionPolicyVersion=1
```

3. Verify the role has the inline policy.

```bash
aws iam get-role-policy --role-name <SpikeRole-physical-id> --policy-name spike-inline-policy
```

4. Change the policy document and bump the version.

```bash
aws ssm put-parameter \
  --name /nuon/spike-install/roles/provision \
  --type String \
  --tier Intelligent-Tiering \
  --value '{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}' \
  --overwrite

aws cloudformation deploy \
  --stack-name ssm-policy-spike \
  --template-file ssm-policy-spike.yaml \
  --capabilities CAPABILITY_NAMED_IAM \
  --parameter-overrides InstallId=spike-install ProvisionPolicyVersion=2
```

5. Re-run `aws iam get-role-policy` and confirm the document now matches version 2, not version 1.

6. Verify the skip path: redeploy with an empty version and confirm the policy is removed.

```bash
aws cloudformation deploy \
  --stack-name ssm-policy-spike \
  --template-file ssm-policy-spike.yaml \
  --capabilities CAPABILITY_NAMED_IAM \
  --parameter-overrides InstallId=spike-install ProvisionPolicyVersion=""

aws iam get-role-policy --role-name <SpikeRole-physical-id> --policy-name spike-inline-policy
```

The last command should fail with `NoSuchEntity`, confirming the `Condition` dropped the `AWS::IAM::RolePolicy` resource.

7. Clean up.

```bash
aws cloudformation delete-stack --stack-name ssm-policy-spike
aws ssm delete-parameter --name /nuon/spike-install/roles/provision
```
