package cloudformation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/awslabs/goformation/v7/cloudformation"
	"github.com/awslabs/goformation/v7/cloudformation/iam"
)

// validateManagedPolicySizes fails the render when a managed policy is over the IAM
// limit. CloudFormation only reports it once the buyer launches the stack, after
// which the whole stack rolls back.
func validateManagedPolicySizes(tmpl *cloudformation.Template) error {
	ids := make([]string, 0, len(tmpl.Resources))
	for id := range tmpl.Resources {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		policy, ok := tmpl.Resources[id].(*iam.ManagedPolicy)
		if !ok {
			continue
		}
		doc, err := json.Marshal(policy.PolicyDocument)
		if err != nil {
			return fmt.Errorf("managed policy %s: %w", id, err)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, doc); err != nil {
			return fmt.Errorf("managed policy %s: %w", id, err)
		}
		if compact.Len() > maxManagedPolicyChars {
			return fmt.Errorf("managed policy %s is %d characters, over the %d character IAM limit", id, compact.Len(), maxManagedPolicyChars)
		}
	}
	return nil
}
