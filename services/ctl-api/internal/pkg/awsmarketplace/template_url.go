package awsmarketplace

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

var (
	regionPattern   = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d{1,2}$`)
	stackARNPattern = regexp.MustCompile(`^arn:(aws[a-z-]*):cloudformation:([a-z0-9-]+):\d{12}:stack/[A-Za-z][A-Za-z0-9-]{0,127}/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

func ValidRegion(region string) bool {
	return regionPattern.MatchString(region)
}

type StackARN struct {
	Partition string
	Region    string
}

// ParseStackARN accepts only CloudFormation stack ARNs, whose region is used
// in the console hostname of the stack update link.
func ParseStackARN(stackID string) (StackARN, bool) {
	m := stackARNPattern.FindStringSubmatch(stackID)
	if m == nil || !ValidRegion(m[2]) {
		return StackARN{}, false
	}
	return StackARN{Partition: m[1], Region: m[2]}, true
}

type TemplateLocation struct {
	Bucket    string
	Region    string
	KeyPrefix string
}

func ParseTemplateURL(raw string) (TemplateLocation, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return TemplateLocation{}, false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Host), ".amazonaws.com")
	if host == strings.ToLower(u.Host) {
		return TemplateLocation{}, false
	}

	var loc TemplateLocation
	switch {
	case strings.HasSuffix(host, ".s3"):
		loc.Bucket, loc.Region = strings.TrimSuffix(host, ".s3"), "us-east-1"
	case strings.Contains(host, ".s3."):
		i := strings.LastIndex(host, ".s3.")
		loc.Bucket, loc.Region = host[:i], host[i+len(".s3."):]
	case strings.Contains(host, ".s3-"):
		i := strings.LastIndex(host, ".s3-")
		loc.Bucket, loc.Region = host[:i], host[i+len(".s3-"):]
	default:
		return TemplateLocation{}, false
	}

	key := strings.TrimPrefix(u.Path, "/")
	if loc.Bucket == "" || loc.Region == "" || key == "" {
		return TemplateLocation{}, false
	}
	if dir := path.Dir(key); dir != "." {
		loc.KeyPrefix = dir + "/"
	}
	return loc, true
}

// StackUpdateURL links to the CloudFormation console of the commercial
// partition, the only one AWS Marketplace Quick Launch serves.
func StackUpdateURL(region, stackID, templateURL string) (string, error) {
	stack, ok := ParseStackARN(stackID)
	if !ok {
		return "", fmt.Errorf("stack ID is not a CloudFormation stack ARN")
	}
	if stack.Partition != "aws" {
		return "", fmt.Errorf("stack %s is not in the aws partition", stackID)
	}
	if region != stack.Region {
		return "", fmt.Errorf("region %q does not match the region of stack %s", region, stackID)
	}
	loc, ok := ParseTemplateURL(templateURL)
	if !ok {
		return "", fmt.Errorf("unable to read the S3 location of template %s", templateURL)
	}
	q := url.Values{}
	q.Set("stackId", stackID)
	q.Set("templateURL", templateURL)
	q.Set("param_MPS3BucketName", loc.Bucket)
	q.Set("param_MPS3BucketRegion", loc.Region)
	q.Set("param_MPS3KeyPrefix", loc.KeyPrefix)
	return fmt.Sprintf("https://%s.console.aws.amazon.com/cloudformation/home?region=%s#/stacks/update/template?%s",
		stack.Region, url.QueryEscape(stack.Region), q.Encode()), nil
}
