package main

import (
	"embed"

	"github.com/nuonco/nuon/bins/nuon-local/cmd"
	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

//go:embed compose.yaml
//go:embed postgres/init/01-extensions.sql
//go:embed clickhouse/config.d/cluster.xml
//go:embed oidc/Dockerfile oidc/main.go
//go:embed log-collector/collect.sh
//go:embed proxy/Caddyfile
//go:embed temporal/setup-namespaces.sh
//go:embed temporal/dynamicconfig.yaml
//go:embed terraform/main.tf terraform/variables.tf terraform/outputs.tf
var embeddedAssets embed.FS

func main() {
	config.EmbeddedAssets = embeddedAssets
	cmd.Execute()
}
