package validate

import (
	"context"
	"errors"
	"strings"

	"github.com/go-playground/validator/v10"

	"github.com/nuonco/nuon/pkg/config"
)

func Validate(ctx context.Context, v *validator.Validate, a *config.AppConfig, opts ...Option) error {
	var o options
	for _, opt := range opts {
		opt(&o)
	}

	var redirectWarnings []string
	redirect := stackTemplateRedirectCheck(o.urlPolicy, &redirectWarnings)

	fns := []func() error{
		func() error {
			return ValidateVersion(a)
		},
		func() error {
			return v.Struct(a)
		},
		func() error {
			return ValidateJSONSchema(ctx, a)
		},
		func() error {
			return ValidateDuplicateComponentNames(a)
		},
		func() error {
			return ValidateDependencies(a)
		},
		func() error {
			return ValidateActionWorkflowTriggers(a)
		},
		func() error {
			return ValidatePolicies(a)
		},
		func() error {
			return ValidatePolicyNames(a)
		},
		func() error {
			return ValidateTriggers(a)
		},

		// NOTE(jm): we are moving validation functions for types into the actual types.
		// We build this validation tooling here, so we can validate as many things up front as possible.
		func() error {
			if a.Secrets != nil {
				return a.Secrets.Validate()
			}
			return nil
		},
		func() error {
			if a.Components != nil {
				return a.Components.Validate()
			}
			return nil
		},
		func() error {
			for _, install := range a.Installs {
				if err := install.Validate(); err != nil {
					return err
				}
			}
			return nil
		},
		func() error {
			return ValidateDefaultLabels(a)
		},
		// TBH, this does not really work
		func() error {
			// return ValidateVars(ctx, a)
			return nil
		},

		// permissions cant be empty, required parameter
		func() error {
			return a.Permissions.Validate()
		},
		func() error {
			return a.BreakGlass.Validate()
		},
		func() error {
			return a.RegistryRetention.Validate()
		},
		func() error {
			return a.AWSMarketplace.Validate()
		},

		func() error {
			return ValidateTemplateRefs(a)
		},
		// The policy runs before the validators that fetch stack templates, so
		// in enforce mode an off-list URL is rejected without being requested.
		func() error {
			return ValidateURLPolicy(o.urlPolicy, a)
		},
		func() error {
			return validateCustomNestedStackOutputs(a, redirect)
		},
		func() error {
			return validateAzureRunnerIdentities(a, redirect)
		},
		func() error {
			return validateAzureCustomNestedStacks(a)
		},
		//
		func() error {
			if err := a.OperationRoles.Validate(); err != nil {
				return err
			}
			if err := a.OperationRoles.ValidateWithConfig(
				a.Components,
				a.Actions,
				a.Permissions,
				a.BreakGlass); err != nil {
				return err
			}
			return nil
		},
		func() error {
			return ValidateGCPCloudSQLDeleteOutsideBreakGlass(a)
		},
	}

	var warnings []string
	for _, fn := range fns {
		err := fn()
		if err == nil {
			continue
		}
		if !config.IsWarningErr(err) {
			return err
		}
		warnings = append(warnings, warningMessage(err))
	}

	warnings = append(warnings, redirectWarnings...)
	if len(warnings) > 0 {
		return config.ErrConfig{
			Description: strings.Join(warnings, "\n"),
			Warning:     true,
		}
	}

	return nil
}

func warningMessage(err error) string {
	var cfgErr config.ErrConfig
	if errors.As(err, &cfgErr) && cfgErr.Description != "" {
		return cfgErr.Description
	}
	return err.Error()
}

func validateAzureCustomNestedStacks(a *config.AppConfig) error {
	if a.Stack == nil {
		return nil
	}
	if err := config.ValidateAzureCustomNestedStacks(a.Stack.Type, a.Stack.CustomNestedStacks); err != nil {
		return err
	}
	if err := config.ValidateAzureUIDefinition(a.Stack.Type, a.Stack.UIDefinition); err != nil {
		return err
	}
	for _, install := range a.Installs {
		if install.StackOverrides == nil {
			continue
		}
		if err := config.ValidateAzureCustomNestedStacks(a.Stack.Type, install.StackOverrides.CustomNestedStacks); err != nil {
			return err
		}
		if err := config.ValidateAzureUIDefinition(a.Stack.Type, install.StackOverrides.UIDefinition); err != nil {
			return err
		}
	}
	return nil
}
