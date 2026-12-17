package cloudformation

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/nuonco/nuon/pkg/appbundle"
)

// AWS Marketplace rejects a role that can create, change or delete resources outside the
// install. The runner's roles may create resources only with the install tag in the stack
// region, change, delete or read the data of only resources tagged or named with the install
// ID, and pass only roles whose name contains the install ID. scopeRunnerRolePolicies
// rewrites the grants of every runner-assumable role to that shape and rejects the ones it
// cannot narrow.

type scopeKind int

const (
	scopeRead scopeKind = iota + 1
	scopeRequestTag
	scopeResourceTag
	scopeByARN
	scopeTagOnCreate
	scopeServiceLinkedRole
	scopeAccountLevel
	scopeRecordNames
	scopeHostedZone
)

type actionScope struct {
	kinds []scopeKind
	// arns replace the service's name prefix ARNs for scopeByARN. {install} is the install ID.
	arns []string
	// why documents an action that has no resource type: why it may run on every resource in
	// the stack region, or why it is rejected.
	why string
	// readException marks a read with no resource type and no condition key. It is rejected
	// unless allowUnscopableReads lets it run on every resource in the stack region.
	readException bool
	// name is the action's canonical name, for the actions a wildcard grant is split into.
	name string
}

// serviceScope says how one service's actions are confined to the install, following the
// condition keys the AWS Service Authorization Reference lists for them. A create runs under
// aws:RequestTag for the resources it makes and aws:ResourceTag for the existing ones it
// uses. Services whose tag conditions are missing or unreliable are confined by name. A nil
// kind list means the action can be neither, and is reported.
type serviceScope struct {
	global bool
	// readByName confines Describe, List and Get by name too, for services whose reads return data.
	readByName bool
	// verbActions marks a service whose actions are HTTP verbs that apply to every resource
	// type, so the vendor's typed resource is the only thing that narrows a read.
	verbActions     bool
	create          []scopeKind
	mutate          []scopeKind
	arns            []string
	actions         map[string]actionScope
	createActionKey string
	unscopableVerbs []string
	hint            string
}

var (
	tagCreate = []scopeKind{scopeRequestTag, scopeResourceTag}
	// byNameOrTag is for resources the install may create outside the tag rules, such as log
	// groups that Lambda creates for a function, which carry its name but not its tags.
	byNameOrTag = []scopeKind{scopeByARN, scopeResourceTag}
	// tagCreateAlone is for creates whose only resource is the one they make, so there is no
	// existing resource for an aws:ResourceTag grant to cover.
	tagCreateAlone = []scopeKind{scopeRequestTag}
	tagMutate      = []scopeKind{scopeResourceTag}
	byName         = []scopeKind{scopeByARN}
	readOnly       = []scopeKind{scopeRead}
	unscopable     = []scopeKind{}
)

func regionalARN(service, resource string) string {
	return "arn:${AWS::Partition}:" + service + ":${AWS::Region}:${AWS::AccountId}:" + resource
}

func globalARN(service, resource string) string {
	return "arn:${AWS::Partition}:" + service + "::${AWS::AccountId}:" + resource
}

// Every RDS resource ARN is <type>:<name>; the default groups are shared by every install.
var rdsARNs = []string{
	regionalARN("rds", "*:{install}*"),
	regionalARN("rds", "pg:default.*"),
	regionalARN("rds", "cluster-pg:default.*"),
	regionalARN("rds", "og:default:*"),
}

// rdsCreateARNs adds the subnet group a new database goes in, which the VPC stack names.
var rdsCreateARNs = append(slices.Clone(rdsARNs), regionalARN("rds", "subgrp:*"))

func tagScoped(actions map[string]actionScope) serviceScope {
	return serviceScope{create: tagCreate, mutate: tagMutate, actions: actions}
}

func scopes(kinds []scopeKind, arns ...string) actionScope {
	return actionScope{kinds: kinds, arns: arns}
}

// accountLevel allows an action that has no resource type on every resource in the stack
// region. Only actions whose effect stays inside what the install itself uses belong here.
func accountLevel(why string) actionScope {
	return actionScope{kinds: []scopeKind{scopeAccountLevel}, why: why}
}

// accountWide rejects an action that has no resource type and changes the whole account.
func accountWide(why string) actionScope {
	return actionScope{kinds: unscopable, why: why}
}

// unscopableRead is a read that returns resource data but has no resource type or condition
// key that could confine it to the install. It is rejected unless allowUnscopableReads is set.
func unscopableRead(name, why string) actionScope {
	return actionScope{kinds: unscopable, why: why, readException: true, name: name}
}

// kindsToApply are the scope kinds an action gets, which for an unscopable read depends on
// allowUnscopableReads.
func (a actionScope) kindsToApply() []scopeKind {
	if a.readException && allowUnscopableReads {
		return readOnly
	}
	return a.kinds
}

// allowUnscopableReads lets runner roles call ecs:DescribeTaskDefinition and
// ssm:GetCommandInvocation. Neither supports a resource type or a condition key, so they
// cannot be pinned to the install. They are read-only, and the grant is limited to the stack's
// region. If AWS Marketplace review rejects them, set this to false: the compile then fails
// on any grant of them.
var allowUnscopableReads = true

// allowHostedZoneLifecycle lets runner roles create, delete, re-attach, retag and comment on
// Route 53 hosted zones. Route 53 has no tag or name condition for these actions, so the grant
// covers every hosted zone in the buyer account, whatever caller condition the policy carried.
// If AWS Marketplace review rejects it, set this to false: the compile then fails on any grant
// of them.
var allowHostedZoneLifecycle = true

var (
	hostedZoneARN       = "arn:${AWS::Partition}:route53:::hostedzone/*"
	hostedZoneLifecycle = []scopeKind{scopeHostedZone}
	recordNames         = []scopeKind{scopeRecordNames}
)

var (
	installRoleARNs = []string{globalARN("iam", "role/{install}*")}
	// The sandboxes name IAM entities with the install ID as a prefix ({install}-cluster-*),
	// a suffix (ebs-csi-{install}) or in the middle (KarpenterNodeInstanceProfile-{install}).
	iamRoleARNs = []string{globalARN("iam", "role/*{install}*")}
	iamARNs     = []string{
		iamRoleARNs[0],
		globalARN("iam", "policy/*{install}*"),
		globalARN("iam", "instance-profile/*{install}*"),
	}
	ecrRepositoryARNs = []string{regionalARN("ecr", "repository/{install}*")}
	launchConfigARNs  = []string{regionalARN("autoscaling", "launchConfiguration:*:launchConfigurationName/{install}*")}
	lambdaLayerARNs   = []string{regionalARN("lambda", "layer:{install}*"), regionalARN("lambda", "layer:{install}*:*")}
	logGroupARNs      = []string{regionalARN("logs", "log-group:*{install}*")}
	logStreamARNs     = []string{regionalARN("logs", "log-group:*{install}*:log-stream:*")}
	kmsAliasARNs      = []string{regionalARN("kms", "alias/{install}*")}
	publicImageARNs   = []string{"arn:${AWS::Partition}:ec2:${AWS::Region}::image/*"}
	ssmParameterARNs  = []string{regionalARN("ssm", "parameter/*{install}*")}
	ssmReadableARNs   = append([]string{"arn:${AWS::Partition}:ssm:${AWS::Region}::parameter/aws/service/*"}, ssmParameterARNs...)
	serviceLinkedRole = globalARN("iam", "role/aws-service-role/*")
)

var runnerActionScopes = map[string]serviceScope{
	"acm": tagScoped(map[string]actionScope{
		"importcertificate":       scopes(tagCreateAlone),
		"requestcertificate":      scopes(tagCreateAlone),
		"putaccountconfiguration": accountWide("it changes certificate expiry events for the whole account"),
	}),
	// API Gateway authorizes HTTP verbs on path ARNs such as /restapis/<id>. Resources it cannot
	// tag are authorized against the tags of the API they belong to.
	"apigateway": {
		create: tagCreate, mutate: tagMutate, verbActions: true,
		actions: map[string]actionScope{
			"get":    scopes(readOnly),
			"post":   scopes(tagCreate),
			"put":    scopes(tagMutate),
			"patch":  scopes(tagMutate),
			"delete": scopes(tagMutate),
		},
	},
	"autoscaling": tagScoped(map[string]actionScope{
		"createautoscalinggroup":    scopes(tagCreateAlone),
		"createlaunchconfiguration": scopes(byName, launchConfigARNs...),
		"deletelaunchconfiguration": scopes(byName, launchConfigARNs...),
		"createorupdatetags":        scopes(tagMutate),
	}),
	"cloudformation": tagScoped(map[string]actionScope{
		"createstack":        scopes(tagCreateAlone),
		"gettemplate":        scopes(tagMutate),
		"gettemplatesummary": scopes(tagMutate),
		"getstackpolicy":     scopes(tagMutate),
		// Cloud Control makes every call with the caller's own permissions on the resource.
		"createresource":        accountLevel("Cloud Control only does what the caller's other permissions allow"),
		"updateresource":        accountLevel("Cloud Control only does what the caller's other permissions allow"),
		"deleteresource":        accountLevel("Cloud Control only does what the caller's other permissions allow"),
		"cancelresourcerequest": accountLevel("Cloud Control only does what the caller's other permissions allow"),
	}),
	// The tagging reads return ARNs and tags, as Describe and List reads do.
	"tag": {
		create: tagCreate, mutate: tagMutate,
		actions: map[string]actionScope{
			"getresources": scopes(readOnly),
			"gettagkeys":   scopes(readOnly),
			"gettagvalues": scopes(readOnly),
		},
	},
	"cloudwatch": tagScoped(map[string]actionScope{
		"putcompositealarm": scopes(tagCreateAlone),
		"putinsightrule":    scopes(tagCreateAlone),
		"putmetricalarm":    scopes(tagCreateAlone),
		"putmetricstream":   scopes(tagCreateAlone),
		"putmetricdata":     accountLevel("metric data points have no resource type; they only land in the namespace the caller names"),
	}),
	"dynamodb": {
		readByName: true, create: byName, mutate: byName,
		arns: []string{regionalARN("dynamodb", "table/{install}*")},
		actions: map[string]actionScope{
			"describeendpoints": scopes(readOnly),
			"describelimits":    scopes(readOnly),
			"listbackups":       scopes(readOnly),
			"listglobaltables":  scopes(readOnly),
			"listtables":        scopes(readOnly),
		},
	},
	"ec2": {
		create: tagCreate, mutate: tagMutate, createActionKey: "ec2:CreateAction",
		actions: map[string]actionScope{
			"createtags":                       scopes([]scopeKind{scopeResourceTag, scopeTagOnCreate}),
			"createlaunchtemplateversion":      scopes(tagMutate),
			"createnetworkaclentry":            scopes(tagMutate),
			"createnetworkinterfacepermission": scopes(tagMutate),
			"createroute":                      scopes(tagMutate),
			"createfleet":                      scopes([]scopeKind{scopeRequestTag, scopeResourceTag, scopeByARN}, publicImageARNs...),
			"requestspotinstances":             scopes([]scopeKind{scopeRequestTag, scopeResourceTag, scopeByARN}, publicImageARNs...),
			"runinstances":                     scopes([]scopeKind{scopeRequestTag, scopeResourceTag, scopeByARN}, publicImageARNs...),
			"registerimage":                    scopes(tagCreate),
			"getconsoleoutput":                 scopes(tagMutate),
			"getconsolescreenshot":             scopes(tagMutate),
			"getlaunchtemplatedata":            scopes(tagMutate),
			"getpassworddata":                  scopes(tagMutate),
			"enableebsencryptionbydefault":     accountWide("it changes EBS encryption for every new volume in the account"),
			"disableebsencryptionbydefault":    accountWide("it changes EBS encryption for every new volume in the account"),
			"modifyebsdefaultkmskeyid":         accountWide("it changes the default EBS key for the whole account"),
			"resetebsdefaultkmskeyid":          accountWide("it changes the default EBS key for the whole account"),
		},
	},
	"ecr": tagScoped(map[string]actionScope{
		"createrepository":            scopes(tagCreateAlone),
		"batchchecklayeravailability": scopes(readOnly),
		"batchgetimage":               scopes(byNameOrTag, ecrRepositoryARNs...),
		"getauthorizationtoken":       scopes(readOnly),
		"getdownloadurlforlayer":      scopes(byNameOrTag, ecrRepositoryARNs...),
	}),
	"ecs": tagScoped(map[string]actionScope{
		"createcluster":                scopes(tagCreateAlone),
		"registertaskdefinition":       scopes(tagCreateAlone),
		"registerdaemontaskdefinition": scopes(tagCreateAlone),
		"describetaskdefinition":       unscopableRead("ecs:DescribeTaskDefinition", "it returns the container definitions, including environment variables, of every task definition in the account"),
		"deregistertaskdefinition":     accountWide("it can deregister any task definition in the account"),
		"deleteaccountsetting":         accountWide("it changes ECS settings for the whole account"),
		"putaccountsetting":            accountWide("it changes ECS settings for the whole account"),
		"putaccountsettingdefault":     accountWide("it changes ECS settings for the whole account"),
	}),
	"eks": {
		create: byName, mutate: byName,
		// Every EKS resource ARN is <type>/<cluster name>[/...].
		arns: []string{regionalARN("eks", "*/{install}*")},
	},
	"elasticache": tagScoped(nil),
	"elasticfilesystem": tagScoped(map[string]actionScope{
		"createfilesystem":      scopes(tagCreateAlone),
		"createmounttarget":     scopes(tagMutate),
		"putaccountpreferences": accountWide("it changes EFS resource ID settings for the whole account"),
	}),
	"elasticloadbalancing": {
		create: tagCreate, mutate: tagMutate, createActionKey: "elasticloadbalancing:CreateAction",
		actions: map[string]actionScope{
			"addtags":            scopes([]scopeKind{scopeResourceTag, scopeTagOnCreate}),
			"createloadbalancer": scopes(tagCreateAlone),
			"createtargetgroup":  scopes(tagCreateAlone),
		},
	},
	"events": tagScoped(map[string]actionScope{
		"createeventbus": scopes(tagCreateAlone),
		"putrule":        scopes(tagCreateAlone),
	}),
	// IAM is confined by name only. Creating a role with tags also authorizes iam:TagRole, and
	// IAM has no condition key that tells that apart from tagging an existing role, so an
	// aws:RequestTag grant would let the runner claim any untagged role in the account.
	"iam": {
		global: true, create: byName, mutate: byName,
		arns: iamARNs,
		actions: map[string]actionScope{
			"passrole":                                scopes(byName, iamRoleARNs...),
			"createservicelinkedrole":                 scopes([]scopeKind{scopeServiceLinkedRole}),
			"deleteservicelinkedrole":                 scopes([]scopeKind{scopeServiceLinkedRole}),
			"createopenidconnectprovider":             scopes(tagCreateAlone),
			"addclientidtoopenidconnectprovider":      scopes(tagMutate),
			"deleteopenidconnectprovider":             scopes(tagMutate),
			"removeclientidfromopenidconnectprovider": scopes(tagMutate),
			"tagopenidconnectprovider":                scopes(tagMutate),
			"untagopenidconnectprovider":              scopes(tagMutate),
			"updateopenidconnectproviderthumbprint":   scopes(tagMutate),
		},
		unscopableVerbs: []string{
			"user", "group", "accesskey", "loginprofile", "samlprovider", "accountalias",
			"accountpasswordpolicy", "mfadevice", "sshpublickey", "servicespecificcredential", "signingcertificate",
		},
	},
	"kms": tagScoped(map[string]actionScope{
		"createkey":              scopes(tagCreateAlone),
		"createcustomkeystore":   accountWide("custom key stores are shared by the whole account"),
		"createalias":            scopes([]scopeKind{scopeByARN, scopeResourceTag}, kmsAliasARNs...),
		"deletealias":            scopes([]scopeKind{scopeByARN, scopeResourceTag}, kmsAliasARNs...),
		"updatealias":            scopes([]scopeKind{scopeByARN, scopeResourceTag}, kmsAliasARNs...),
		"creategrant":            scopes(tagMutate),
		"generaterandom":         scopes(readOnly),
		"getparametersforimport": scopes(tagMutate),
	}),
	"lambda": tagScoped(map[string]actionScope{
		"getfunction":                  scopes(tagMutate),
		"getfunctionconfiguration":     scopes(tagMutate),
		"getlayerversion":              scopes(byName, lambdaLayerARNs...),
		"addlayerversionpermission":    scopes(byName, lambdaLayerARNs...),
		"deletelayerversion":           scopes(byName, lambdaLayerARNs...),
		"publishlayerversion":          scopes(byName, lambdaLayerARNs...),
		"removelayerversionpermission": scopes(byName, lambdaLayerARNs...),
		"createeventsourcemapping":     scopes(unscopable),
		"deleteeventsourcemapping":     scopes(unscopable),
		"updateeventsourcemapping":     scopes(unscopable),
	}),
	"logs": tagScoped(map[string]actionScope{
		"createloggroup":         scopes(tagCreateAlone),
		"createlogdelivery":      accountLevel("vended log delivery, such as API Gateway access logs, has no resource type"),
		"updatelogdelivery":      accountLevel("vended log delivery, such as API Gateway access logs, has no resource type"),
		"deletelogdelivery":      accountLevel("vended log delivery, such as API Gateway access logs, has no resource type"),
		"putresourcepolicy":      accountLevel("the CloudWatch Logs resource policy that lets services deliver logs has no resource type"),
		"deleteresourcepolicy":   accountLevel("the CloudWatch Logs resource policy that lets services deliver logs has no resource type"),
		"putaccountpolicy":       accountWide("account policies apply to every log group in the account"),
		"deleteaccountpolicy":    accountWide("account policies apply to every log group in the account"),
		"createlogstream":        scopes(byName, logStreamARNs...),
		"deletelogstream":        scopes(byName, logStreamARNs...),
		"getlogevents":           scopes(byName, logStreamARNs...),
		"putlogevents":           scopes(byName, logStreamARNs...),
		"putdeliverydestination": scopes(tagCreateAlone),
		"putdeliverysource":      scopes(tagCreateAlone),
		"putdestination":         scopes(tagCreateAlone),
		"filterlogevents":        scopes(byNameOrTag, logGroupARNs...),
		"getloggroupfields":      scopes(byNameOrTag, logGroupARNs...),
		"getlogrecord":           scopes(byNameOrTag, logGroupARNs...),
		"getqueryresults":        scopes(byNameOrTag, logGroupARNs...),
		"startlivetail":          scopes(byNameOrTag, logGroupARNs...),
		"startquery":             scopes(byNameOrTag, logGroupARNs...),
		"unmask":                 scopes(byNameOrTag, logGroupARNs...),
	}),
	"rds": {
		create: byName, mutate: byName,
		arns: rdsARNs,
		// AWS names the final snapshot of a cluster that Cloud Control deletes. The call also
		// needs the source, which stays confined to the install's name.
		actions: map[string]actionScope{
			"createdbclustersnapshot":         scopes(byName, regionalARN("rds", "*:{install}*"), regionalARN("rds", "cluster-snapshot:*")),
			"createdbsnapshot":                scopes(byName, regionalARN("rds", "*:{install}*"), regionalARN("rds", "snapshot:*")),
			"createdbcluster":                 scopes(byName, rdsCreateARNs...),
			"createdbinstance":                scopes(byName, rdsCreateARNs...),
			"restoredbclusterfromsnapshot":    scopes(byName, rdsCreateARNs...),
			"restoredbclustertopointintime":   scopes(byName, rdsCreateARNs...),
			"restoredbinstancefromdbsnapshot": scopes(byName, rdsCreateARNs...),
			"restoredbinstancetopointintime":  scopes(byName, rdsCreateARNs...),
		},
	},
	"route53": {
		global: true,
		actions: map[string]actionScope{
			"changeresourcerecordsets":      scopes(recordNames, hostedZoneARN),
			"createhostedzone":              scopes(hostedZoneLifecycle),
			"deletehostedzone":              scopes(hostedZoneLifecycle, hostedZoneARN),
			"associatevpcwithhostedzone":    scopes(hostedZoneLifecycle, hostedZoneARN),
			"disassociatevpcfromhostedzone": scopes(hostedZoneLifecycle, hostedZoneARN),
			"changetagsforresource":         scopes(hostedZoneLifecycle, hostedZoneARN),
			"updatehostedzonecomment":       scopes(hostedZoneLifecycle, hostedZoneARN),
		},
		hint: "Route 53 has no tag or name conditions; scope Resource to the hosted zone ARN",
	},
	"s3": {
		readByName: true, create: byName, mutate: byName,
		// The trailing wildcard also matches every object key in the install's buckets.
		arns: []string{"arn:${AWS::Partition}:s3:::{install}*"},
		actions: map[string]actionScope{
			"getaccountpublicaccessblock": scopes(readOnly),
			"listallmybuckets":            scopes(readOnly),
		},
	},
	"secretsmanager": tagScoped(map[string]actionScope{
		"createsecret":        scopes(tagCreateAlone),
		"batchgetsecretvalue": scopes(unscopable),
		"getrandompassword":   scopes(readOnly),
		"getsecretvalue":      scopes(tagMutate),
	}),
	"sns": tagScoped(map[string]actionScope{
		"createtopic":      scopes(tagCreateAlone),
		"setsmsattributes": accountWide("it changes SMS settings for the whole account"),
	}),
	"sqs": tagScoped(map[string]actionScope{"createqueue": scopes(tagCreateAlone)}),
	"ssm": {
		arns: ssmParameterARNs,
		actions: map[string]actionScope{
			"addtagstoresource":       scopes(byName),
			"deleteparameter":         scopes(byName),
			"deleteparameters":        scopes(byName),
			"getcommandinvocation":    unscopableRead("ssm:GetCommandInvocation", "it returns the output of any command run in the account"),
			"getdocument":             scopes(byName, regionalARN("ssm", "document/*{install}*"), "arn:${AWS::Partition}:ssm:${AWS::Region}::document/AWS-*"),
			"getparameter":            scopes(byName, ssmReadableARNs...),
			"getparameterhistory":     scopes(byName, ssmReadableARNs...),
			"getparameters":           scopes(byName, ssmReadableARNs...),
			"getparametersbypath":     scopes(byName, ssmReadableARNs...),
			"labelparameterversion":   scopes(byName),
			"putparameter":            scopes(byName),
			"removetagsfromresource":  scopes(byName),
			"unlabelparameterversion": scopes(byName),
		},
	},
	"sts": {
		global: true, create: byName, mutate: byName, arns: installRoleARNs,
		actions: map[string]actionScope{
			"decodeauthorizationmessage": scopes(readOnly),
			"getaccesskeyinfo":           scopes(readOnly),
			"getcalleridentity":          scopes(readOnly),
			"getfederationtoken":         scopes(unscopable),
			"getsessiontoken":            scopes(unscopable),
		},
	},
	"account":       {global: true},
	"budgets":       {global: true},
	"ce":            {global: true},
	"cloudfront":    {global: true},
	"health":        {global: true},
	"organizations": {global: true},
	"pricing":       {global: true},
	"support":       {global: true},
	"execute-api": {
		hint: "execute-api has no tag or name conditions; name the API ID in Resource",
	},
}

// unknownServiceScope applies to services runnerActionScopes does not list. Both tag conditions
// fail closed: an action that does not support them is denied, never widened.
var unknownServiceScope = serviceScope{create: tagCreate, mutate: tagMutate}

// accountlessResources are resource types whose ARNs carry no account, so a wildcard account
// on them becomes an empty one rather than the stack's account.
var accountlessResources = map[string][]string{
	"ec2": {"image/", "snapshot/", "fpga-image/"},
	"ssm": {"parameter/aws/"},
}

type actionPlan struct {
	kinds           []scopeKind
	regional        bool
	typedReads      bool
	arns            []string
	createActionKey string
	// companions are actions a wildcard is not scoped as a whole for; each is planned alone.
	companions []string
}

func isReadVerb(verb string) bool {
	v := strings.ToLower(verb)
	return strings.HasPrefix(v, "describe") || strings.HasPrefix(v, "list") || strings.HasPrefix(v, "get")
}

// isDataReadVerb reports a read that may return a resource's contents rather than its
// metadata. In a service the compiler does not know, it is confined like a change.
func isDataReadVerb(verb string) bool {
	return strings.HasPrefix(strings.ToLower(verb), "get")
}

// isTaggingVerb reports an action such as CreateTags that only adds tags. Treated as a create,
// its aws:RequestTag grant would let the runner tag, and so claim, a resource it does not own.
func isTaggingVerb(verb string) bool {
	v := strings.ToLower(verb)
	return strings.HasPrefix(v, "tag") || strings.HasPrefix(v, "untag") || strings.HasSuffix(v, "tag") ||
		strings.HasSuffix(v, "tags") || strings.Contains(v, "tagging")
}

func isCreateVerb(verb string) bool {
	if isTaggingVerb(verb) {
		return false
	}
	v := strings.ToLower(verb)
	for _, p := range []string{"create", "run", "allocate", "request", "import", "copy"} {
		if strings.HasPrefix(v, p) {
			return true
		}
	}
	return false
}

func planAction(action string) (actionPlan, string) {
	if action == "*" {
		return actionPlan{}, "grants every action"
	}
	svc, verb, ok := splitIAMAction(action)
	if !ok {
		return actionPlan{}, "is not a service:action name"
	}
	svc = strings.ToLower(svc)
	if strings.ContainsAny(svc, "*?") {
		return actionPlan{}, "grants actions across services"
	}
	rule, known := runnerActionScopes[svc]
	if !known {
		rule = unknownServiceScope
	}
	plan := actionPlan{regional: !rule.global, typedReads: rule.verbActions, arns: rule.arns, createActionKey: rule.createActionKey}
	if strings.ContainsAny(verb, "*?") {
		return planWildcard(svc, verb, rule, known, plan)
	}

	lv := strings.ToLower(verb)
	if override, ok := rule.actions[lv]; ok {
		return withKinds(plan, override)
	}
	for _, s := range rule.unscopableVerbs {
		if !isReadVerb(verb) && strings.Contains(lv, s) {
			return actionPlan{}, fmt.Sprintf("acts on IAM %ss, which no runner role may create or change", s)
		}
	}
	if isReadVerb(verb) {
		switch {
		case rule.readByName:
			plan.kinds = byName
		case !known && isDataReadVerb(verb):
			plan.kinds = tagMutate
		default:
			plan.kinds = readOnly
		}
		return plan, ""
	}
	kinds := rule.mutate
	if isCreateVerb(verb) {
		kinds = rule.create
	}
	return withKinds(plan, actionScope{kinds: kinds})
}

func withKinds(plan actionPlan, override actionScope) (actionPlan, string) {
	kinds := override.kindsToApply()
	if len(kinds) == 0 && override.why != "" {
		return actionPlan{}, "has no resource to scope to the install, and " + override.why
	}
	if len(kinds) == 0 {
		return actionPlan{}, "supports neither an install tag condition nor an install name prefix"
	}
	if sameKinds(kinds, hostedZoneLifecycle) && !allowHostedZoneLifecycle {
		return actionPlan{}, "manages whole Route 53 hosted zones, which cannot be scoped to the install; it needs a documented AWS Marketplace exception"
	}
	plan.kinds = kinds
	if len(override.arns) > 0 {
		plan.arns = override.arns
	}
	return plan, ""
}

// planWildcard narrows an action pattern only when every action it can match is scoped the
// same way: reads that return no data, or a service confined entirely by name.
func planWildcard(svc, verb string, rule serviceScope, known bool, plan actionPlan) (actionPlan, string) {
	pattern := svc + ":" + verb
	var overrides []scopeKind
	var exceptions []string
	for _, name := range sortedKeys(rule.actions) {
		override := rule.actions[name]
		if actionPatternMatches(pattern, svc+":"+name) {
			if override.readException && allowUnscopableReads {
				exceptions = append(exceptions, override.name)
				continue
			}
			overrides = append(overrides, override.kinds...)
			if len(override.kinds) == 0 {
				return actionPlan{}, fmt.Sprintf("covers %s:%s, which cannot be scoped; list the actions explicitly", svc, name)
			}
		}
	}
	only := func(allowed ...scopeKind) bool {
		for _, k := range overrides {
			found := false
			for _, a := range allowed {
				found = found || k == a
			}
			if !found {
				return false
			}
		}
		return true
	}

	prefix := strings.TrimRight(verb, "*?")
	readPattern := !strings.ContainsAny(prefix, "*?") && prefix != "" && isReadVerb(prefix)
	if readPattern {
		if !known && isDataReadVerb(prefix) {
			plan.kinds = tagMutate
			return plan, ""
		}
		if rule.readByName && only(scopeRead, scopeByARN) {
			plan.kinds = byName
			return plan, ""
		}
		// The pattern's other reads stay confined by name; the excepted ones are granted alone
		// so the wildcard cannot widen them.
		if len(exceptions) > 0 && len(overrides) > 0 && len(rule.arns) > 0 && only(scopeByARN) {
			plan.kinds = byName
			plan.companions = exceptions
			return plan, ""
		}
		if !rule.readByName && only(scopeRead) {
			plan.kinds = readOnly
			return plan, ""
		}
	}
	if svc != "iam" && sameKinds(rule.create, byName) && sameKinds(rule.mutate, byName) && only(scopeRead, scopeByARN) && len(rule.arns) > 0 {
		plan.kinds = byName
		plan.arns = rule.arns
		return plan, ""
	}
	return actionPlan{}, "is a wildcard over actions that need different scoping; list the actions explicitly"
}

func sameKinds(a, b []scopeKind) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (m marketplaceRewriter) installSentinel() string {
	for _, id := range m.identities {
		if id.SecretKey == installIDSecretKey {
			return id.Sentinel
		}
	}
	return ""
}

type runnerPolicyDoc struct {
	roles    []string
	policy   string
	resource map[string]any
	doc      map[string]any
}

type scopeOffense struct {
	where    string
	action   string
	resource string
	reason   string
}

func (o scopeOffense) String() string {
	if o.action == "" {
		return fmt.Sprintf("%s: %s", o.where, o.reason)
	}
	return fmt.Sprintf("%s grants %s on %s: %s", o.where, o.action, o.resource, o.reason)
}

// scopeRunnerRolePolicies runs on the template before install identities become dynamic
// references, so the install sentinel it writes into conditions and ARNs is rewritten with
// every other one, and before the workload boundary is derived from these policies.
func scopeRunnerRolePolicies(doc, resources map[string]any, install, resourceTagDomain string) error {
	installKey := InstallTagKey(resourceTagDomain)
	roles := runnerRoles(resources, RunnerAssumableTagKey(resourceTagDomain))
	if len(roles) == 0 {
		return nil
	}
	var offenses []scopeOffense
	for _, id := range sortedKeys(roles) {
		props, _ := resources[id].(map[string]any)["Properties"].(map[string]any)
		for _, arn := range awsManagedPolicyARNs(props["ManagedPolicyArns"]) {
			if _, ok := boundableManagedPolicies[arn]; !ok {
				offenses = append(offenses, scopeOffense{
					where:  "role " + id,
					reason: fmt.Sprintf("attaches the AWS managed policy %s, which cannot be scoped to the install; replace it with the actions the role needs", arn[strings.LastIndex(arn, "/")+1:]),
				})
			}
		}
	}

	docs := runnerPolicyDocuments(resources, roles)
	if len(docs) > 0 && install == "" {
		return fmt.Errorf("runner role policies cannot be scoped to the install: the template has no install ID")
	}
	params, _ := doc["Parameters"].(map[string]any)
	s := policyScoper{install: install, installTagKey: installKey, params: params}
	for _, d := range docs {
		before := -1
		if d.resource["Type"] == "AWS::IAM::ManagedPolicy" {
			n, err := renderedPolicyDocumentLength(d.resource)
			if err != nil {
				return err
			}
			before = n
		}
		offenses = append(offenses, s.scopeDocument(d)...)
		if before >= 0 && before <= maxManagedPolicyChars {
			n, err := renderedPolicyDocumentLength(d.resource)
			if err != nil {
				return err
			}
			if n > maxManagedPolicyChars {
				return fmt.Errorf("managed policy %s is %d characters once scoped to the install, over the %d character IAM limit", d.policy, n, maxManagedPolicyChars)
			}
		}
	}
	if len(offenses) == 0 {
		return nil
	}
	lines := make([]string, 0, len(offenses))
	for _, o := range offenses {
		lines = append(lines, "  - "+o.String())
	}
	sort.Strings(lines)
	return fmt.Errorf("AWS Marketplace rejects runner role grants that are not scoped to the install. "+
		"Name each resource {{.nuon.install.id}}-<name> in Resource, or pin it with a condition on aws:ResourceTag/%s = {{.nuon.install.id}}:\n%s",
		installKey, strings.Join(lines, "\n"))
}

var marketplaceRepositoryPrefix = regexp.MustCompile(`^[a-z0-9]+(?:[._/-][a-z0-9]+)*$`)

// Exception to install scoping: sync uses the dynamically selected deploy role, so
// only runner roles already able to push to ECR need the vendor's source images.
// Add these compiler-owned grants after scoping vendor policies but before deriving
// the boundary. Marketplace login needs Resource * in us-east-1 even for other
// stack regions; the token cannot authorize repository access by itself.
func (m marketplaceRewriter) grantMarketplaceImagePull(resources map[string]any, prefix string) error {
	if len(prefix)+len("/x") > 256 || !marketplaceRepositoryPrefix.MatchString(prefix) || m.contains(prefix) {
		return fmt.Errorf("invalid AWS Marketplace repository_prefix %q", prefix)
	}
	roles := runnerRoles(resources, RunnerAssumableTagKey(m.resourceTagDomain))
	actions := map[string][]string{}
	for _, d := range runnerPolicyDocuments(resources, roles) {
		for _, raw := range allowStatements(d.doc) {
			allowed := extractStringList(raw.(map[string]any)["Action"])
			for _, id := range d.roles {
				actions[id] = append(actions[id], allowed...)
			}
		}
	}
	for _, id := range sortedKeys(actions) {
		if !actionCoveredByList("ecr:PutImage", actions[id]) || !actionCoveredByList("ecr:GetAuthorizationToken", actions[id]) {
			continue
		}
		props := resourceProperties(resources[id])
		policies, _ := props["Policies"].([]any)
		props["Policies"] = append(policies, map[string]any{
			"PolicyName": "MarketplaceImagePull",
			"PolicyDocument": map[string]any{
				"Version": "2012-10-17",
				"Statement": []any{
					map[string]any{
						"Effect": "Allow", "Resource": "*", "Action": "ecr:GetAuthorizationToken",
						"Condition": map[string]any{"StringEquals": map[string]any{"aws:RequestedRegion": "us-east-1"}},
					},
					map[string]any{
						"Effect":   "Allow",
						"Action":   []any{"ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer"},
						"Resource": "arn:aws:ecr:us-east-1:709825985650:repository/" + prefix + "/*",
					},
				},
			},
		})
	}
	return nil
}

func runnerRoles(resources map[string]any, assumableTagKey string) map[string]bool {
	out := map[string]bool{}
	for id, raw := range resources {
		rsrc, _ := raw.(map[string]any)
		if rsrc["Type"] != "AWS::IAM::Role" {
			continue
		}
		props, _ := rsrc["Properties"].(map[string]any)
		tags, _ := props["Tags"].([]any)
		for _, t := range tags {
			tag, _ := t.(map[string]any)
			key, _ := tag["Key"].(string)
			if tag["Value"] != "true" || !runnerAssumableTagMatch(key, assumableTagKey) {
				continue
			}
			out[id] = true
		}
	}
	return out
}

func runnerAssumableTagMatch(key, want string) bool {
	if want != "" {
		return key == want
	}
	return strings.HasPrefix(key, "runner.") && strings.HasSuffix(key, "/assumable")
}

func awsManagedPolicyARNs(v any) []string {
	var out []string
	switch node := v.(type) {
	case string:
		if strings.Contains(node, ":iam::aws:policy/") {
			out = append(out, node)
		}
	case []any:
		for _, item := range node {
			out = append(out, awsManagedPolicyARNs(item)...)
		}
	case map[string]any:
		if branch, ok := node["Fn::If"].([]any); ok && len(branch) == 3 {
			return append(awsManagedPolicyARNs(branch[1]), awsManagedPolicyARNs(branch[2])...)
		}
		if arn, ok := literalManagedPolicyARN(node); ok {
			return awsManagedPolicyARNs(arn)
		}
	}
	return out
}

func runnerPolicyDocuments(resources map[string]any, roles map[string]bool) []runnerPolicyDoc {
	names := map[string]string{}
	managed := map[string][]string{}
	var docs []runnerPolicyDoc
	for _, id := range sortedKeys(roles) {
		props, _ := resources[id].(map[string]any)["Properties"].(map[string]any)
		if name, ok := literalRoleName(props["RoleName"]); ok {
			names[name] = id
		}
		inline, _ := props["Policies"].([]any)
		for _, p := range inline {
			policy, _ := p.(map[string]any)
			if d, ok := policy["PolicyDocument"].(map[string]any); ok {
				docs = append(docs, runnerPolicyDoc{roles: []string{id}, policy: fmt.Sprint(policy["PolicyName"]), resource: policy, doc: d})
			}
		}
		for _, ref := range collectRefs(props["ManagedPolicyArns"]) {
			managed[ref] = append(managed[ref], id)
		}
	}

	for _, id := range sortedKeys(resources) {
		rsrc, _ := resources[id].(map[string]any)
		props, _ := rsrc["Properties"].(map[string]any)
		d, _ := props["PolicyDocument"].(map[string]any)
		if d == nil {
			continue
		}
		var attached []string
		switch rsrc["Type"] {
		case "AWS::IAM::Policy":
			for _, ref := range collectRefs(props["Roles"]) {
				if roles[ref] {
					attached = append(attached, ref)
				}
			}
			for _, name := range extractStringList(props["Roles"]) {
				if role, ok := names[name]; ok {
					attached = append(attached, role)
				}
			}
		case "AWS::IAM::ManagedPolicy":
			attached = managed[id]
		}
		if len(attached) > 0 {
			docs = append(docs, runnerPolicyDoc{roles: attached, policy: id, resource: rsrc, doc: d})
		}
	}
	return docs
}

type policyScoper struct {
	install       string
	installTagKey string
	params        map[string]any
}

func (s policyScoper) scopeDocument(d runnerPolicyDoc) []scopeOffense {
	var stmts []any
	switch st := d.doc["Statement"].(type) {
	case []any:
		stmts = st
	case map[string]any:
		stmts = []any{st}
	default:
		return nil
	}
	used := map[string]bool{}
	for _, raw := range stmts {
		if stmt, ok := raw.(map[string]any); ok {
			if sid, ok := stmt["Sid"].(string); ok {
				used[sid] = true
			}
		}
	}

	var offenses []scopeOffense
	out := make([]any, 0, len(stmts))
	for i, raw := range stmts {
		stmt, ok := raw.(map[string]any)
		if !ok || stmt["Effect"] != "Allow" {
			out = append(out, raw)
			continue
		}
		where := fmt.Sprintf("role %s policy %s statement %d", strings.Join(d.roles, ","), d.policy, i)
		if sid, ok := stmt["Sid"].(string); ok && sid != "" {
			where = fmt.Sprintf("role %s policy %s statement %s", strings.Join(d.roles, ","), d.policy, sid)
		}
		scoped, offs := s.scopeStatement(where, stmt, used)
		offenses = append(offenses, offs...)
		out = append(out, scoped...)
	}
	d.doc["Statement"] = mergeEquivalentStatements(out)
	return offenses
}

var mergeableStatementKeys = map[string]bool{"Sid": true, "Effect": true, "Action": true, "Resource": true, "Condition": true}

// mergeEquivalentStatements folds statements with the same effect, resources and condition
// into one, which allows exactly what they allowed apart. Scoping splits every vendor
// statement by rule, so without this the same tag condition repeats once per statement.
func mergeEquivalentStatements(stmts []any) []any {
	type merged struct {
		stmt    map[string]any
		actions []string
		count   int
	}
	byKey := map[string]*merged{}
	var order []any
	for _, raw := range stmts {
		stmt, ok := raw.(map[string]any)
		key, mergeable := statementScopeKey(stmt)
		if !ok || !mergeable {
			order = append(order, raw)
			continue
		}
		if m, exists := byKey[key]; exists {
			m.actions = append(m.actions, extractStringList(stmt["Action"])...)
			m.count++
			continue
		}
		m := &merged{stmt: stmt, actions: extractStringList(stmt["Action"]), count: 1}
		byKey[key] = m
		order = append(order, m)
	}

	out := make([]any, 0, len(order))
	for _, item := range order {
		m, ok := item.(*merged)
		if !ok {
			out = append(out, item)
			continue
		}
		if m.count == 1 {
			out = append(out, m.stmt)
			continue
		}
		actions := dedupeStrings(m.actions)
		sort.Strings(actions)
		stmt := withStatement(m.stmt, actions, extractAnyList(m.stmt["Resource"]), conditionOf(m.stmt), "")
		delete(stmt, "Sid")
		out = append(out, stmt)
	}
	return out
}

func statementScopeKey(stmt map[string]any) (string, bool) {
	if stmt == nil {
		return "", false
	}
	for k := range stmt {
		if !mergeableStatementKeys[k] {
			return "", false
		}
	}
	actions := extractStringList(stmt["Action"])
	resources := extractAnyList(stmt["Resource"])
	if len(actions) == 0 || len(resources) == 0 {
		return "", false
	}
	keys := make([]string, 0, len(resources))
	for _, r := range resources {
		keys = append(keys, canonicalJSONKey(r))
	}
	sort.Strings(keys)
	return fmt.Sprintf("%v|%s|%s", stmt["Effect"], strings.Join(keys, ","), canonicalJSONKey(stmt["Condition"])), true
}

func conditionOf(stmt map[string]any) map[string]any {
	cond, _ := stmt["Condition"].(map[string]any)
	return cond
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}

func (s policyScoper) scopeStatement(where string, stmt map[string]any, used map[string]bool) ([]any, []scopeOffense) {
	for _, key := range []string{"NotAction", "NotResource"} {
		if _, ok := stmt[key]; ok {
			return []any{stmt}, []scopeOffense{{where: where, reason: "uses " + key + ", which cannot be scoped to the install; list the actions and resources it allows"}}
		}
	}
	actions := extractStringList(stmt["Action"])
	resources := extractAnyList(stmt["Resource"])
	if len(actions) == 0 || len(resources) == 0 {
		return []any{stmt}, nil
	}
	cond, _ := stmt["Condition"].(map[string]any)

	var offenses []scopeOffense
	for _, name := range s.unpatternedParameters(resources, cond) {
		offenses = append(offenses, scopeOffense{
			where:  where,
			reason: fmt.Sprintf("references parameter %s, which needs a Default and an AllowedPattern or the Marketplace review treats it as *", name),
		})
	}

	cond = fixConditionAccounts(cond)
	if s.conditionPinsInstallResourceTag(cond) {
		return []any{withStatement(stmt, actions, fixResourceAccounts(resources), cond, "")}, offenses
	}

	var broad, specific []any
	for _, r := range resources {
		if typeless, ok := s.broadResource(r); ok {
			if typeless {
				broad = append(broad, "*")
			} else {
				broad = append(broad, fixWildcardAccount(r))
			}
			continue
		}
		specific = append(specific, fixWildcardAccount(r))
	}
	broad = dedupeAnySlice(broad)
	if len(broad) > 1 && listHasStar(broad) {
		broad = []any{"*"}
	}

	var out []any
	if len(specific) > 0 {
		out = append(out, withStatement(stmt, actions, specific, cond, ""))
	}
	if len(broad) == 0 {
		return out, offenses
	}

	groups := &scopedGroups{byKey: map[string]*scopedGroup{}}
	for _, action := range actions {
		plan, reason := planAction(action)
		if reason != "" {
			offenses = append(offenses, scopeOffense{where: where, action: action, resource: describeResources(broad), reason: s.withHint(action, reason)})
			continue
		}
		for _, kind := range plan.kinds {
			if kind == scopeServiceLinkedRole && !hasConditionKey(cond, "iam:AWSServiceName") {
				offenses = append(offenses, scopeOffense{where: where, action: action, resource: describeResources(broad), reason: "needs an iam:AWSServiceName condition naming the services whose roles it creates"})
				continue
			}
			groups.add(s.group(kind, plan, broad, cond), action)
		}
		for _, companion := range plan.companions {
			companionPlan, reason := planAction(companion)
			if reason != "" {
				offenses = append(offenses, scopeOffense{where: where, action: companion, resource: describeResources(broad), reason: reason})
				continue
			}
			for _, kind := range companionPlan.kinds {
				groups.add(s.group(kind, companionPlan, broad, cond), companion)
			}
		}
	}

	base, _ := stmt["Sid"].(string)
	for _, g := range groups.order {
		sid := ""
		if base != "" {
			sid = uniqueSid(base+g.suffix, used)
		}
		out = append(out, withStatement(stmt, g.actions, g.resources, g.cond, sid))
	}
	return out, offenses
}

func (s policyScoper) withHint(action, reason string) string {
	svc, verb, _ := splitIAMAction(action)
	rule, ok := runnerActionScopes[strings.ToLower(svc)]
	if !ok || rule.hint == "" {
		return reason
	}
	if override, ok := rule.actions[strings.ToLower(verb)]; ok && (override.why != "" || sameKinds(override.kinds, hostedZoneLifecycle)) {
		return reason
	}
	return reason + "; " + rule.hint
}

type scopedGroup struct {
	key       string
	suffix    string
	actions   []string
	resources []any
	cond      map[string]any
}

type scopedGroups struct {
	byKey map[string]*scopedGroup
	order []*scopedGroup
}

func (g *scopedGroups) add(group *scopedGroup, action string) {
	existing, ok := g.byKey[group.key]
	if !ok {
		g.byKey[group.key] = group
		g.order = append(g.order, group)
		existing = group
	}
	for _, a := range existing.actions {
		if a == action {
			return
		}
	}
	existing.actions = append(existing.actions, action)
}

// everyResource is the resource of a statement pinned by an install tag condition. A typed
// wildcard ARN would add nothing the tag does not already confine, and would keep the
// statement from merging with the others in the workload boundary.
var everyResource = []any{"*"}

func regionCondition(cond map[string]any) map[string]any {
	return withCondition(cond, "StringEquals", "aws:RequestedRegion", map[string]any{"Ref": "AWS::Region"})
}

func (s policyScoper) group(kind scopeKind, plan actionPlan, broad []any, cond map[string]any) *scopedGroup {
	switch kind {
	case scopeRead:
		// Every other read action reads only its own resource type, so a typed wildcard such as
		// certificate/* allows no less than "*" and only keeps reads from merging.
		resources := everyResource
		if plan.typedReads {
			resources = broad
		}
		g := &scopedGroup{key: fmt.Sprintf("read|%t|%s", plan.regional, canonicalJSONKey(resources)), suffix: "Read", resources: resources, cond: cond}
		if plan.regional {
			g.cond = regionCondition(cond)
		}
		return g
	case scopeRequestTag:
		c := withCondition(cond, "StringEquals", "aws:RequestTag/"+s.installTagKey, s.install)
		if plan.regional {
			c = regionCondition(c)
		}
		return &scopedGroup{key: fmt.Sprintf("request|%t", plan.regional), suffix: "Create", resources: everyResource, cond: c}
	case scopeResourceTag:
		return &scopedGroup{key: "resource", suffix: "Tagged", resources: everyResource, cond: withCondition(cond, "StringEquals", "aws:ResourceTag/"+s.installTagKey, s.install)}
	case scopeTagOnCreate:
		// The create call that tags the resource was itself allowed only with the install tag.
		c := withCondition(cond, "Null", plan.createActionKey, "false")
		return &scopedGroup{key: "tagoncreate|" + plan.createActionKey, suffix: "TagOnCreate", resources: everyResource, cond: c}
	case scopeServiceLinkedRole:
		return &scopedGroup{key: "slr", suffix: "ServiceLinkedRole", resources: []any{map[string]any{"Fn::Sub": serviceLinkedRole}}, cond: cond}
	case scopeAccountLevel:
		g := &scopedGroup{key: fmt.Sprintf("account|%t", plan.regional), suffix: "Account", resources: everyResource, cond: cond}
		if plan.regional {
			g.cond = regionCondition(cond)
		}
		return g
	case scopeRecordNames:
		// Route 53 lowercases record names and drops the trailing dot before matching. The
		// sandboxes name the install's zones <install>.<domain> and internal.<install>.<domain>.
		if s.conditionPinsRecordNames(cond) {
			return &scopedGroup{
				key: "records", suffix: "Records", resources: []any{map[string]any{"Fn::Sub": hostedZoneARN}}, cond: cond,
			}
		}
		names := []any{s.install + ".*", "*." + s.install + ".*"}
		return &scopedGroup{
			key: "records", suffix: "Records", resources: []any{map[string]any{"Fn::Sub": hostedZoneARN}},
			cond: withCondition(cond, "ForAllValues:StringLike", "route53:ChangeResourceRecordSetsNormalizedRecordNames", names),
		}
	case scopeHostedZone:
		g := &scopedGroup{key: "hostedzone|" + strings.Join(plan.arns, ","), suffix: "HostedZone", resources: everyResource, cond: cond}
		if len(plan.arns) > 0 {
			g.resources = []any{map[string]any{"Fn::Sub": hostedZoneARN}}
		}
		return g
	}

	arns := make([]any, 0, len(plan.arns))
	hasRegion := true
	for _, t := range plan.arns {
		rendered := strings.ReplaceAll(t, "{install}", s.install)
		arns = append(arns, map[string]any{"Fn::Sub": rendered})
		if parts := splitARN(rendered, 6); len(parts) == 6 && parts[3] == "" {
			hasRegion = false
		}
	}
	c := cond
	needsRegion := plan.regional && !hasRegion
	if needsRegion {
		c = regionCondition(cond)
	}
	return &scopedGroup{key: fmt.Sprintf("arn|%s|%t", strings.Join(plan.arns, ","), needsRegion), suffix: "Named", resources: arns, cond: c}
}

// conditionPinsInstallResourceTag reports whether an exact StringEquals on a resource's tags
// confines a statement to the install. ec2:ResourceTag, autoscaling:ResourceTag and the like
// are AWS's per-service spellings of aws:ResourceTag.
func (s policyScoper) conditionPinsInstallResourceTag(cond map[string]any) bool {
	return s.conditionPinsTag(cond, func(key string) bool {
		svc, tag, ok := strings.Cut(key, ":resourcetag/")
		return ok && svc != "" && tag != ""
	})
}

// conditionPinsInstallRequestTag reports whether an exact StringEquals on aws:RequestTag makes
// a create tag what it creates with the install ID. It says nothing about existing resources.
func (s policyScoper) conditionPinsInstallRequestTag(cond map[string]any) bool {
	return s.conditionPinsTag(cond, func(key string) bool {
		tag, ok := strings.CutPrefix(key, "aws:requesttag/")
		return ok && tag != ""
	})
}

func (s policyScoper) conditionPinsTag(cond map[string]any, isTagKey func(string) bool) bool {
	for op, raw := range cond {
		if !strings.EqualFold(op, "StringEquals") {
			continue
		}
		keys, _ := raw.(map[string]any)
		for k, v := range keys {
			if !isTagKey(strings.ToLower(k)) {
				continue
			}
			values := extractAnyList(v)
			pinned := len(values) > 0
			for _, item := range values {
				pinned = pinned && strings.Contains(canonicalJSONKey(item), s.install)
			}
			if pinned {
				return true
			}
		}
	}
	return false
}

// buyerDomainRecord matches a record name that ends in an install input, such as
// *.<root_domain>: the buyer's own domain, fixed when they launch the stack.
var buyerDomainRecord = regexp.MustCompile(`(^|\.)` + appbundle.InputPlaceholderPrefix + `[A-Za-z0-9_-]+__$`)

// conditionPinsRecordNames reports whether a condition already limits every record in the
// change to names that hold the install ID or end in an install input.
func (s policyScoper) conditionPinsRecordNames(cond map[string]any) bool {
	for op, raw := range cond {
		switch strings.TrimPrefix(strings.ToLower(op), "forallvalues:") {
		case "stringequals", "stringlike":
		default:
			continue
		}
		keys, _ := raw.(map[string]any)
		for k, v := range keys {
			if !strings.EqualFold(k, "route53:ChangeResourceRecordSetsNormalizedRecordNames") {
				continue
			}
			values := extractAnyList(v)
			pinned := len(values) > 0
			for _, item := range values {
				name, ok := item.(string)
				pinned = pinned && ok && (strings.Contains(name, s.install+".") || buyerDomainRecord.MatchString(name))
			}
			if pinned {
				return true
			}
		}
	}
	return false
}

// untypedResources are services whose ARNs name the resource without a type prefix.
var untypedResources = map[string]bool{"s3": true, "sqs": true, "sns": true}

// broadResource reports whether a resource reaches beyond what it names: "*", or an ARN whose
// name starts with a wildcard, such as instance/*. A literal name or name prefix is kept as
// the vendor wrote it. typeless is set when the ARN does not even pin a resource type, so it
// grants exactly what "*" does.
func (s policyScoper) broadResource(r any) (typeless bool, broad bool) {
	if str, ok := r.(string); ok && str == "*" {
		return true, true
	}
	pattern, _, ok := extractARNPattern(r)
	if !ok {
		return false, false
	}
	parts := splitARN(pattern, 6)
	if len(parts) < 6 {
		return false, false
	}
	if strings.ContainsAny(parts[2], "*?") || parts[5] == "*" {
		return true, true
	}
	if strings.Contains(parts[5], s.install) {
		return false, false
	}
	name := parts[5]
	if path, ok := strings.CutPrefix(name, "/"); ok {
		// A path-style ARN such as API Gateway's /restapis/<id> names a whole collection when
		// the path stops at the resource type.
		_, rest, named := strings.Cut(path, "/")
		if !named {
			return false, true
		}
		name = rest
	} else if i := strings.IndexAny(name, "/:"); i >= 0 && !untypedResources[parts[2]] {
		name = name[i+1:]
	}
	return false, name == "" || strings.HasPrefix(name, "*") || strings.HasPrefix(name, "?")
}

func (s policyScoper) unpatternedParameters(resources []any, cond map[string]any) []string {
	refs := map[string]bool{}
	collectParameterRefs(resources, s.params, refs)
	collectParameterRefs(cond, s.params, refs)
	var out []string
	for _, name := range sortedKeys(refs) {
		param, _ := s.params[name].(map[string]any)
		if param["Default"] == nil || param["AllowedPattern"] == nil {
			out = append(out, name)
		}
	}
	return out
}

func collectParameterRefs(v any, params map[string]any, refs map[string]bool) {
	switch node := v.(type) {
	case map[string]any:
		if ref, ok := node["Ref"].(string); ok && len(node) == 1 {
			if _, isParam := params[ref]; isParam {
				refs[ref] = true
			}
			return
		}
		if sub, ok := node["Fn::Sub"]; ok && len(node) == 1 {
			body, _ := literalSub(sub)
			var vars map[string]any
			if list, isList := sub.([]any); isList && len(list) == 2 {
				vars, _ = list[1].(map[string]any)
				collectParameterRefs(vars, params, refs)
			}
			for _, match := range subVarPattern.FindAllStringSubmatch(body, -1) {
				if _, shadowed := vars[match[1]]; shadowed {
					continue
				}
				if _, isParam := params[match[1]]; isParam {
					refs[match[1]] = true
				}
			}
			return
		}
		for _, child := range node {
			collectParameterRefs(child, params, refs)
		}
	case []any:
		for _, child := range node {
			collectParameterRefs(child, params, refs)
		}
	}
}

func hasConditionKey(cond map[string]any, key string) bool {
	for _, raw := range cond {
		keys, _ := raw.(map[string]any)
		for k := range keys {
			if strings.EqualFold(k, key) {
				return true
			}
		}
	}
	return false
}

func withCondition(cond map[string]any, op, key string, value any) map[string]any {
	out := map[string]any{}
	for o, raw := range cond {
		if keys, ok := raw.(map[string]any); ok {
			copied := make(map[string]any, len(keys))
			for k, v := range keys {
				copied[k] = v
			}
			out[o] = copied
			continue
		}
		out[o] = raw
	}
	inner, _ := out[op].(map[string]any)
	if inner == nil {
		inner = map[string]any{}
		out[op] = inner
	}
	inner[key] = value
	return out
}

func withStatement(stmt map[string]any, actions []string, resources []any, cond map[string]any, sid string) map[string]any {
	out := make(map[string]any, len(stmt))
	for k, v := range stmt {
		out[k] = v
	}
	out["Action"] = actionValue(actions)
	if len(resources) == 1 {
		out["Resource"] = resources[0]
	} else {
		out["Resource"] = resources
	}
	if len(cond) > 0 {
		out["Condition"] = cond
	} else {
		delete(out, "Condition")
	}
	if sid != "" {
		out["Sid"] = sid
	}
	return out
}

func uniqueSid(base string, used map[string]bool) string {
	sid := base
	for n := 2; used[sid]; n++ {
		sid = fmt.Sprintf("%s%d", base, n)
	}
	used[sid] = true
	return sid
}

func describeResources(resources []any) string {
	parts := make([]string, 0, len(resources))
	for _, r := range resources {
		if s, ok := r.(string); ok {
			parts = append(parts, s)
			continue
		}
		if pattern, _, ok := extractARNPattern(r); ok {
			parts = append(parts, pattern)
			continue
		}
		parts = append(parts, canonicalJSONKey(r))
	}
	return strings.Join(parts, ", ")
}

func fixResourceAccounts(resources []any) []any {
	out := make([]any, len(resources))
	for i, r := range resources {
		out[i] = fixWildcardAccount(r)
	}
	return out
}

func fixConditionAccounts(cond map[string]any) map[string]any {
	if len(cond) == 0 {
		return cond
	}
	out := make(map[string]any, len(cond))
	for op, raw := range cond {
		keys, ok := raw.(map[string]any)
		if !ok {
			out[op] = raw
			continue
		}
		copied := make(map[string]any, len(keys))
		for k, v := range keys {
			if list, isList := v.([]any); isList {
				copied[k] = fixResourceAccounts(list)
				continue
			}
			copied[k] = fixWildcardAccount(v)
		}
		out[op] = copied
	}
	return out
}

// fixWildcardAccount replaces a wildcard account in an ARN with the stack's account, or with
// no account for resource types whose ARNs never carry one.
func fixWildcardAccount(v any) any {
	switch node := v.(type) {
	case string:
		if !strings.HasPrefix(node, "arn:") {
			return node
		}
		parts := splitARN(node, 6)
		account, ok := scopedAccount(parts)
		if !ok {
			return node
		}
		for i := range parts {
			parts[i] = escapeSub(parts[i])
		}
		parts[4] = account
		joined := strings.Join(parts, ":")
		if !strings.Contains(joined, "${") {
			return joined
		}
		return map[string]any{"Fn::Sub": joined}
	case map[string]any:
		if len(node) != 1 {
			return node
		}
		switch sub := node["Fn::Sub"].(type) {
		case string:
			if fixed, ok := fixSubBody(sub); ok {
				return map[string]any{"Fn::Sub": fixed}
			}
		case []any:
			if len(sub) == 2 {
				if body, ok := sub[0].(string); ok {
					if fixed, ok := fixSubBody(body); ok {
						return map[string]any{"Fn::Sub": []any{fixed, sub[1]}}
					}
				}
			}
		}
	}
	return v
}

func fixSubBody(body string) (string, bool) {
	if !strings.HasPrefix(body, "arn:") {
		return "", false
	}
	parts := splitARN(body, 6)
	account, ok := scopedAccount(parts)
	if !ok {
		return "", false
	}
	parts[4] = account
	return strings.Join(parts, ":"), true
}

func scopedAccount(parts []string) (string, bool) {
	if len(parts) != 6 || parts[4] != "*" {
		return "", false
	}
	for _, prefix := range accountlessResources[parts[2]] {
		if strings.HasPrefix(parts[5], prefix) {
			return "", true
		}
	}
	return "${AWS::AccountId}", true
}
