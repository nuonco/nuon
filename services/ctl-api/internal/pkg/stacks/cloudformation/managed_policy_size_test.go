package cloudformation

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/awslabs/goformation/v7/cloudformation"
	"github.com/awslabs/goformation/v7/cloudformation/iam"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func managedPolicyOfSize(t *testing.T, size int) *iam.ManagedPolicy {
	t.Helper()
	prefix := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"`
	suffix := `"}]}`
	doc := prefix + strings.Repeat("a", size-len(prefix)-len(suffix)) + suffix
	require.Len(t, doc, size)
	return &iam.ManagedPolicy{PolicyDocument: json.RawMessage(doc)}
}

func TestValidateManagedPolicySizes(t *testing.T) {
	tmpl := cloudformation.NewTemplate()
	tmpl.Resources["AtLimit"] = managedPolicyOfSize(t, maxManagedPolicyChars)
	require.NoError(t, validateManagedPolicySizes(tmpl))

	tmpl.Resources["NamedPolicyEksProvision"] = managedPolicyOfSize(t, maxManagedPolicyChars+1)
	err := validateManagedPolicySizes(tmpl)
	require.Error(t, err)
	assert.Contains(t, err.Error(), fmt.Sprintf("managed policy NamedPolicyEksProvision is %d characters", maxManagedPolicyChars+1))
}

func TestValidateManagedPolicySizesIgnoresWhitespace(t *testing.T) {
	tmpl := cloudformation.NewTemplate()
	padded := `{"Version":"2012-10-17",` + strings.Repeat(" ", maxManagedPolicyChars) + `"Statement":[]}`
	tmpl.Resources["Padded"] = &iam.ManagedPolicy{PolicyDocument: json.RawMessage(padded)}
	require.NoError(t, validateManagedPolicySizes(tmpl))
}
