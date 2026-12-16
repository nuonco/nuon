package ociregistry

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"

	"github.com/distribution/distribution/v3/configuration"
	"github.com/distribution/distribution/v3/registry"
	"github.com/distribution/distribution/v3/registry/auth"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/filesystem"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/s3-aws"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/ociregistrytoken"
)

type Params struct {
	fx.In

	LC         fx.Lifecycle
	Shutdowner fx.Shutdowner
	L          *zap.Logger
	Cfg        *internal.Config
}

// Server runs the OCI registry, plus a second listener for cleanup.
type Server struct {
	l          *zap.Logger
	registry   *registry.Registry
	internal   *http.Server
	shutdowner fx.Shutdowner
}

func New(params Params) (*Server, error) {
	if (params.Cfg.OCIRegistryStorageBucket == "") == (params.Cfg.OCIRegistryStoragePath == "") {
		return nil, errors.New("set either oci_registry_storage_bucket or oci_registry_storage_path to run the registry")
	}
	if os.Getenv("OTEL_TRACES_EXPORTER") == "" {
		os.Setenv("OTEL_TRACES_EXPORTER", "none")
	}

	signer, err := ociregistrytoken.New(params.Cfg.OCIRegistryTokenSecret)
	if err != nil {
		return nil, err
	}
	if err := auth.Register(authName, func(map[string]any) (auth.AccessController, error) {
		return &accessController{signer: signer}, nil
	}); err != nil {
		return nil, fmt.Errorf("unable to register registry auth: %w", err)
	}

	ctx := context.Background()
	l := params.L.Named("oci-registry")
	cfg := registryConfig(params.Cfg)

	g := &gate{}
	c, err := newCleaner(ctx, l, cfg, g, params.Cfg.OCIRegistryDrainTimeout)
	if err != nil {
		return nil, err
	}

	registry.RegisterHandler(func(_ *configuration.Configuration, next http.Handler) http.Handler {
		return g.middleware(next)
	})
	reg, err := registry.NewRegistry(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("unable to create registry: %w", err)
	}

	mux := http.NewServeMux()
	mux.Handle("POST /cleanup", c)

	s := &Server{
		l:          l,
		registry:   reg,
		internal:   &http.Server{Addr: net.JoinHostPort("", params.Cfg.OCIRegistryInternalHTTPPort), Handler: mux},
		shutdowner: params.Shutdowner,
	}
	params.LC.Append(fx.Hook{OnStart: s.start, OnStop: s.stop})
	return s, nil
}

func registryConfig(cfg *internal.Config) *configuration.Configuration {
	out := &configuration.Configuration{
		Storage: storageConfig(cfg),
		Auth:    configuration.Auth{authName: configuration.Parameters{}},
	}
	out.HTTP.RelativeURLs = true
	out.Log.Level = "info"
	out.Log.Formatter = "json"
	out.Log.AccessLog.Disabled = true
	out.HTTP.Addr = net.JoinHostPort("", cfg.OCIRegistryHTTPPort)
	out.Catalog.MaxEntries = 1000
	out.Tags.MaxTags = 1000
	return out
}

func storageConfig(cfg *internal.Config) configuration.Storage {
	out := configuration.Storage{"delete": configuration.Parameters{"enabled": true}}
	if cfg.OCIRegistryStoragePath != "" {
		out["filesystem"] = configuration.Parameters{"rootdirectory": cfg.OCIRegistryStoragePath}
		return out
	}

	s3 := configuration.Parameters{
		"bucket":         cfg.OCIRegistryStorageBucket,
		"region":         cfg.OCIRegistryStorageRegion,
		"forcepathstyle": cfg.OCIRegistryStorageForcePathStyle,
	}
	if cfg.OCIRegistryStorageEndpoint != "" {
		s3["regionendpoint"] = cfg.OCIRegistryStorageEndpoint
	}
	out["s3"] = s3
	return out
}

func (s *Server) start(context.Context) error {
	go s.serve("registry", s.registry.ListenAndServe)
	go s.serve("internal", s.internal.ListenAndServe)
	return nil
}

func (s *Server) serve(name string, listen func() error) {
	err := listen()
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		return
	}
	s.l.Error("listener stopped unexpectedly", zap.String("listener", name), zap.Error(err))
	if err := s.shutdowner.Shutdown(fx.ExitCode(1)); err != nil {
		s.l.Warn("unable to request shutdown", zap.Error(err))
	}
}

func (s *Server) stop(ctx context.Context) error {
	return errors.Join(s.internal.Shutdown(ctx), s.registry.Shutdown(ctx))
}
