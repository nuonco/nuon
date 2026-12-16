package fxmodules

import (
	"go.uber.org/fx"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/ociregistry"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/telemetry"
)

// OCIRegistryModule runs the registry without the database or Temporal.
var OCIRegistryModule = fx.Module("oci-registry",
	fx.Provide(internal.NewConfig),
	fx.WithLogger(log.NewFXLog),
	fx.Provide(telemetry.NewConfig),
	fx.Provide(log.New),
	fx.Provide(ociregistry.New),
	fx.Invoke(func(*ociregistry.Server) {}),
)
