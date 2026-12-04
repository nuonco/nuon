package cloudformation

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/awslabs/goformation/v7/cloudformation"
	nestedcloudformation "github.com/awslabs/goformation/v7/cloudformation/cloudformation"
	"gopkg.in/yaml.v3"

	"github.com/nuonco/nuon/pkg/urlpolicy"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
)

// these parameter values should never be provided by the customer. these are always provided by nuon.
// as a result, if they are specified as input Params, we ensure the values are configurable only by us
// by excluding them from the Parameters for the nested stack.
var ReservedParamNames = []string{"ClusterName", "Namespaces", "NuonInstallID", "NuonAppID", "NuonOrgID"}

func (tpl *Templates) getClusterName(inp *stacks.TemplateInput) string {
	// NOTE: we need to provide a cluster name to the eks vpc template in order to pre-tag the subnets
	// historically, we've pre-emptively used the install.id. this is not necessarily the best
	// because it's forced us to re-tag subnets in the sandbox. that's fine but we prefer it to be
	// more correct. this method attempts to fetch a cluster_name from the inputs and uses that, if
	// present.
	// NOTE: this decision is essentially encoding a convention but this is fine because we consider mapping
	// one well-known input to a parameter to be uncontroversial.

	if inp.Install.CurrentInstallInputs != nil {
		if val, ok := inp.Install.CurrentInstallInputs.Values["cluster_name"]; ok && val != nil {
			return *val
		}
	}

	return inp.Install.ID
}

// VPCNestedStack returns a nested stack template for VPC resources
func (tpl *Templates) getVPCNestedStack(inp *stacks.TemplateInput, t tagBuilder) (*nestedcloudformation.Stack, map[string]cloudformation.Parameter, map[string]struct{}, error) {
	parameters, defaultParameters, reservedInTemplate, outputs, err := tpl.extractNestedStackParameters(inp.AppCfg.StackConfig.VPCNestedTemplateURL)
	if err != nil {
		// A shared app-version template has no real install waiting on this fetch,
		// but a vendor template it cannot read is not something it can safely
		// render around either: any nested template fetch failure fails the
		// render the same way it fails a per-install render.
		return nil, nil, nil, fmt.Errorf("VPC nested stack: %w", err)
	}

	// these common params should always be set by nuon so they are explicitly
	// set aside so they can override any template values
	commonParams := map[string]string{
		"NuonInstallID": inp.Install.ID,
		"NuonAppID":     inp.Install.AppID,
		"NuonOrgID":     inp.Install.OrgID,
	}

	// only include ClusterName if the nested template defines it as a parameter,
	// otherwise CloudFormation will fail with an unknown parameter error
	if reservedInTemplate["ClusterName"] {
		commonParams["ClusterName"] = tpl.getClusterName(inp)
	}

	// merge specific params into common params
	maps.Copy(parameters, commonParams)

	if err := tpl.applyNestedStackParameters(inp, "VPC", inp.AppCfg.StackConfig.VPCNestedTemplateURL, parameters, defaultParameters); err != nil {
		return nil, nil, nil, err
	}

	stack := &nestedcloudformation.Stack{
		Parameters: parameters,
		TemplateURL: cloudformation.Join("", []any{
			inp.AppCfg.StackConfig.VPCNestedTemplateURL,
		}),
		Tags: t.apply(nil, "vpc"),
	}

	return stack, defaultParameters, outputs, nil
}

type cfnParameterShape struct {
	Type        string      `yaml:"Type" json:"Type"`
	Description string      `yaml:"Description" json:"Description,omitempty"`
	Default     interface{} `yaml:"Default" json:"Default,omitempty"`
	MinValue    *float64    `yaml:"MinValue" json:"MinValue,omitempty"`
	MaxValue    *float64    `yaml:"MaxValue" json:"MaxValue,omitempty"`
}

type cfnTemplateShape struct {
	Parameters map[string]cfnParameterShape `yaml:"Parameters"`
	Outputs    map[string]struct{}          `yaml:"Outputs"`
}

// templateFetchClient fetches the vendor-supplied nested stack template URLs
// referenced by app config. It only reaches https endpoints on the public
// internet; see stacks.NewTemplateFetchClient. Tests swap it for an insecure
// client so they can serve templates from localhost.
var templateFetchClient = stacks.NewTemplateFetchClient()

// WithTemplateFetchClient returns a copy that fetches vendor URLs with client.
// It exists for tests outside this package that serve templates from
// localhost; production code never overrides the client.
func (tpl *Templates) WithTemplateFetchClient(client *http.Client) *Templates {
	cp := *tpl
	cp.fetchClient = client
	return &cp
}

func (tpl *Templates) templateClient() *http.Client {
	if tpl.fetchClient != nil {
		return tpl.fetchClient
	}
	return templateFetchClient
}

// DeclaresParameter reports whether the template at templateURL declares the
// named CloudFormation parameter (e.g. a pre-v0.4.0 runner nested template
// still declaring RunnerApiToken). It returns an error, rather than false,
// when the template cannot be fetched or parsed: a fetch failure must fail
// the render, not silently read as "parameter absent".
func (tpl *Templates) DeclaresParameter(templateURL, name string) (bool, error) {
	tmpl, err := tpl.fetchTemplate(templateURL)
	if err != nil {
		return false, err
	}
	_, ok := tmpl.Parameters[name]
	return ok, nil
}

// NestedTemplateParameter describes one parameter a nested stack template
// declares, as discovered by FetchNestedTemplateParameters.
type NestedTemplateParameter struct {
	Type       string
	Default    string
	HasDefault bool
}

// FetchNestedTemplateParameters fetches the template at templateURL and
// returns every parameter it declares, excluding ReservedParamNames and
// additionalReserved (parameters Nuon always sets itself, never surfaced to
// an install). Used by the shared app-version template renderer to lift a
// nested template's own parameters to the top level.
func (tpl *Templates) FetchNestedTemplateParameters(templateURL string, additionalReserved ...string) (map[string]NestedTemplateParameter, error) {
	tmpl, err := tpl.fetchTemplate(templateURL)
	if err != nil {
		return nil, err
	}

	out := make(map[string]NestedTemplateParameter, len(tmpl.Parameters))
	for name, p := range tmpl.Parameters {
		if slices.Contains(ReservedParamNames, name) || slices.Contains(additionalReserved, name) {
			continue
		}
		np := NestedTemplateParameter{Type: p.Type}
		if p.Default != nil {
			np.HasDefault = true
			np.Default = fmt.Sprintf("%v", p.Default)
		}
		out[name] = np
	}
	return out, nil
}

func (tpl *Templates) urlPolicy() *urlpolicy.Policy {
	if tpl.cfg == nil {
		return nil
	}
	return tpl.cfg.URLPolicy
}

func (tpl *Templates) fetchTemplate(templateURL string) (*cfnTemplateShape, error) {
	resp, err := stacks.GetTemplate(tpl.templateClient(), tpl.urlPolicy(), templateURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d fetching %s", resp.StatusCode, templateURL)
	}

	// The client fails the read past stacks.MaxTemplateFetchBytes.
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var tmpl cfnTemplateShape
	if strings.HasSuffix(templateURL, ".json") {
		err = json.Unmarshal(body, &tmpl)
	} else {
		err = yaml.Unmarshal(body, &tmpl)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to parse template: %w", err)
	}

	return &tmpl, nil
}

func (tpl *Templates) extractNestedStackParameters(templateURL string, additionalReservedNames ...string) (map[string]string, map[string]cloudformation.Parameter, map[string]bool, map[string]struct{}, error) {
	params := map[string]string{}
	defaultParams := map[string]cloudformation.Parameter{}
	reservedInTemplate := map[string]bool{}
	templateOutputs := map[string]struct{}{}

	tmpl, err := tpl.fetchTemplate(templateURL)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("failed to fetch template %s: %w", templateURL, err)
	}

	for paramName, param := range tmpl.Parameters {
		if slices.Contains(ReservedParamNames, paramName) || slices.Contains(additionalReservedNames, paramName) {
			reservedInTemplate[paramName] = true
			continue
		}

		params[paramName] = cloudformation.Ref(paramName)

		cfnParam := cloudformation.Parameter{
			Type:    param.Type,
			Default: param.Default,
		}
		if param.Description != "" {
			desc := param.Description
			cfnParam.Description = &desc
		}
		defaultParams[paramName] = cfnParam
	}

	templateOutputs = tmpl.Outputs
	return params, defaultParams, reservedInTemplate, templateOutputs, nil
}

type firstClassOutput struct {
	resource   string
	outputName string
}

func (tpl *Templates) extractFirstClassOutputs(templateURLs map[string]string) map[string]firstClassOutput {
	outputs := map[string]firstClassOutput{}
	for resourceName, templateURL := range templateURLs {
		if templateURL == "" {
			continue
		}
		tmpl, err := tpl.fetchTemplate(templateURL)
		if err != nil {
			continue
		}
		for outputName := range tmpl.Outputs {
			outputs[outputName] = firstClassOutput{
				resource:   resourceName,
				outputName: outputName,
			}
		}
	}
	return outputs
}
