package helpers

import (
	"context"
	"strings"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/pkg/config/refs"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	pkgstate "github.com/nuonco/nuon/services/ctl-api/internal/pkg/state"
)

func (h *Helpers) GetInstallOutputsState(ctx context.Context, installID string) (*state.State, error) {
	st := &state.State{}
	for _, partial := range []pkgstate.PartialName{pkgstate.PartialComponents, pkgstate.PartialSandbox, pkgstate.PartialStack} {
		if err := h.regenerateStalePartial(ctx, &app.Install{ID: installID}, partial, st, true); err != nil {
			return nil, err
		}
	}
	if err := h.HydrateOutputSensitivity(ctx, st); err != nil {
		return nil, err
	}
	return st, nil
}

func ComponentOutputValues(cfg *app.ComponentConfigConnection, st *state.State) (map[string]state.OutputValue, error) {
	references := append([]refs.Ref(nil), cfg.Refs...)
	name := cfg.Component.Name
	if name == "" {
		name = cfg.ComponentName
	}
	if st.Inputs != nil {
		for _, override := range []string{config.HelmValuesOverrideInputName(name), config.TFVarsOverrideInputName(name)} {
			references = append(references, refs.ParseFieldRefs(st.Inputs.Inputs[override])...)
		}
	}
	return OutputValues(references, st)
}

func OutputValues(references []refs.Ref, st *state.State) (map[string]state.OutputValue, error) {
	data, err := st.AsMap()
	if err != nil {
		return nil, err
	}
	values := make(map[string]state.OutputValue)
	for _, ref := range references {
		var path string
		switch ref.Type {
		case refs.RefTypeComponents:
			path = "components." + ref.Name + ".outputs." + ref.Value
		case refs.RefTypeSandbox:
			path = "sandbox.outputs." + ref.Name
		case refs.RefTypeInstallStack:
			path = "install_stack.outputs." + ref.Name
		default:
			continue
		}
		var value any = data
		present := true
		for _, key := range strings.Split(path, ".") {
			obj, ok := value.(map[string]any)
			if !ok {
				present = false
				break
			}
			value, present = obj[key]
			if !present {
				break
			}
		}
		if !present {
			value = nil
		}
		output := state.OutputValue{Present: present, Value: value}
		prefix, rest, _ := strings.Cut(path, ".outputs.")
		if sensitive, ok := st.OutputSensitivity[prefix+".outputs."+strings.SplitN(rest, ".", 2)[0]]; ok {
			output.Sensitive = &sensitive
		}
		if err := output.Redact(); err != nil {
			return nil, err
		}
		values[path] = output
	}
	return values, nil
}
