package appbundle

import "github.com/nuonco/nuon/pkg/render"

// RenderStackInputDefault renders an aws_marketplace stack_input_defaults value. Only the
// install ID is available.
func RenderStackInputDefault(value, installID string) (string, error) {
	return render.RenderV2(value, map[string]any{
		"nuon": map[string]any{"install": map[string]any{"id": installID}},
	})
}
