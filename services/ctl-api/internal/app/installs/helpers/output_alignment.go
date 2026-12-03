package helpers

import (
	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/pkg/config/refs"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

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
		output := state.LookupOutput(data, path)
		values[path] = output
	}
	return values, nil
}
