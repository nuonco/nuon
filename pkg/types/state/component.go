package state

func NewComponentsState() *ComponentsState {
	return &ComponentsState{
		Components: make(map[string]*ComponentState, 0),
	}
}

type ComponentsStateLegacy map[string]any

type ComponentsState struct {
	Populated bool `json:"populated"`

	Components map[string]*ComponentState `json:"components"`
}

func NewComponentState() *ComponentState {
	return &ComponentState{
		Outputs: make(map[string]interface{}),
	}
}

type ComponentState struct {
	Populated          bool                   `json:"populated"`
	Status             string                 `json:"status"`
	BuildID            string                 `json:"build_id"`
	DeployID           string                 `json:"deploy_id,omitempty"`
	ComponentID        string                 `json:"component_id"`
	InstallComponentID string                 `json:"install_component_id"`
	Name               string                 `json:"name"`
	Outputs            map[string]interface{} `json:"outputs" faker:"componentOutputs"`
	OutputSources      map[string]string      `json:"output_sources,omitempty"`
}
