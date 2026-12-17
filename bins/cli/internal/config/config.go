package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/mitchellh/go-homedir"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

const (
	defaultFilePath         string = "~/.nuon"
	defaultAPIURL           string = "https://api.nuon.co"
	defaultConfigFileEnvVar string = "NUON_CONFIG_FILE"
	defaultGitHubAppName    string = "nuon-connect"
)

// config holds config values, read from the `~/.nuon` config file and env vars.
type Config struct {
	*viper.Viper

	APIToken   string `mapstructure:"api_token"`
	APIURL     string `mapstructure:"api_url"`
	OrgID      string `mapstructure:"org_id"`
	InstallID  string `mapstructure:"install_id"`
	AppID      string `mapstructure:"app_id"`
	WorkflowID string `mapstructure:"workflow_id"`

	Debug   bool `mapstructure:"debug"`
	Preview bool `mapstructure:"preview"`

	Interactive bool `mapstructure:"-"`

	// internal configuration, not designed to be used by users
	GitHubAppName string `mapstructure:"github_app_name"`
	APIURLSource  string `mapstructure:"-"`
	Env           string `mapstructure:"-"`
	UserID        string `mapstructure:"-"`
	// ConfigFlag is the -C/--config value when that flag was passed. Empty
	// when the process is using the default config file.
	ConfigFlag string `mapstructure:"-"`
	// AgentCommand is the cobra command path for this process. Not persisted.
	AgentCommand string `mapstructure:"-"`
	// Agent is the coding agent that launched this process, or empty for a
	// person. When set, Interactive is false. Not persisted.
	Agent string `mapstructure:"-"`
}

// NewConfig creates a new config instance.
func NewConfig(customFilepath string) (*Config, error) {
	cfg := &Config{
		Viper:         viper.New(),
		APIURL:        defaultAPIURL,
		GitHubAppName: defaultGitHubAppName,
		Debug:         Debug(),
		Preview:       Preview(),
	}

	// Read values from config file.
	if err := cfg.readConfigFile(customFilepath); err != nil {
		return nil, err
	}

	// Read values from env vars.
	cfg.SetEnvPrefix("NUON")
	cfg.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	cfg.AutomaticEnv()

	// Set global config values
	if cfg.GetString("api_token") != "" {
		cfg.APIToken = cfg.GetString("api_token")
	}
	if cfg.GetString("api_url") != "" {
		cfg.APIURL = cfg.GetString("api_url")
		if os.Getenv("NUON_API_URL") != "" {
			cfg.APIURLSource = "NUON_API_URL env"
		} else {
			cfgFile := cfg.ConfigFileUsed()
			if home, err := homedir.Dir(); err == nil {
				cfgFile = strings.Replace(cfgFile, home, "~", 1)
			}
			cfg.APIURLSource = cfgFile
		}
	}
	if cfg.GetString("org_id") != "" {
		cfg.OrgID = cfg.GetString("org_id")
	}
	if cfg.GetString("install_id") != "" {
		cfg.InstallID = cfg.GetString("install_id")
	}
	if cfg.GetString("app_id") != "" {
		cfg.AppID = cfg.GetString("app_id")
	}
	if cfg.GetString("workflow_id") != "" {
		cfg.WorkflowID = cfg.GetString("workflow_id")
	}
	if cfg.GetString("github_app_name") != "" {
		cfg.GitHubAppName = cfg.GetString("github_app_name")
	}

	cfg.Interactive = IsInteractive()
	cfg.Env = cfg.envFromAPIURL(cfg.APIURL)

	return cfg, nil
}

// readConfigFile reads config values from a yaml file at ~/.nuon
func (c *Config) readConfigFile(customFP string) error {
	cfgFP := defaultFilePath
	isDefault := true
	if customFP != "" && customFP != cfgFP {
		cfgFP = customFP
		isDefault = false
	}
	if os.Getenv(defaultConfigFileEnvVar) != "" {
		cfgFP = os.Getenv(defaultConfigFileEnvVar)
	}

	var err error
	cfgFP, err = homedir.Expand(cfgFP)
	if err != nil {
		return fmt.Errorf("unable to expand home directory: %w", err)
	}

	c.SetConfigFile(cfgFP)
	c.SetConfigType("yaml")

	err = c.ReadInConfig()
	if err == nil {
		return nil
	}

	nfe := &viper.ConfigFileNotFoundError{}
	if errors.As(err, &nfe) {
		if isDefault {
			return nil
		}

		return nil
	}

	if errors.Is(err, os.ErrNotExist) {
		if isDefault {
			return nil
		}

		return err
	}

	return fmt.Errorf("unable to load config file: %w", err)
}

// ExplicitFlagAnnotation marks a Cobra flag so BindCobraFlags never populates
// it from config files or NUON_* environment variables.
const ExplicitFlagAnnotation = "nuon_explicit_only"

// MarkFlagExplicit prevents BindCobraFlags from binding config or env defaults
// to the named flags on cmd.
func MarkFlagExplicit(cmd *cobra.Command, names ...string) {
	for _, name := range names {
		f := cmd.Flags().Lookup(name)
		if f == nil {
			continue
		}
		if f.Annotations == nil {
			f.Annotations = map[string][]string{}
		}
		f.Annotations[ExplicitFlagAnnotation] = []string{"true"}
	}
}

const cobraMutuallyExclusiveAnnotation = "cobra_annotation_mutually_exclusive"

func anyMutuallyExclusiveSibling(flags *pflag.FlagSet, f *pflag.Flag, match func(*pflag.Flag) bool) bool {
	for _, group := range f.Annotations[cobraMutuallyExclusiveAnnotation] {
		for _, member := range strings.Fields(group) {
			if member == f.Name {
				continue
			}
			if other := flags.Lookup(member); other != nil && match(other) {
				return true
			}
		}
	}
	return false
}

// BindCobraFlags binds config values to the flags of the provided cobra command.
// A config or env value never fills a flag whose mutually exclusive sibling
// was passed on the command line. Deprecated aliases bind after the flags that
// replace them, so an ambient value for the replacement wins.
func (c *Config) BindCobraFlags(cmd *cobra.Command) {
	if c == nil || c.Viper == nil {
		return
	}
	flags := cmd.Flags()
	explicit := map[string]bool{}
	flags.Visit(func(f *pflag.Flag) { explicit[f.Name] = true })

	bind := func(f *pflag.Flag) {
		name := strings.ReplaceAll(f.Name, "-", "_")
		// `preview` is the NUON_PREVIEW feature gate (config.Preview()), not a
		// cobra flag value.
		if name == "preview" || f.Changed || !c.IsSet(name) || len(f.Annotations[ExplicitFlagAnnotation]) > 0 {
			return
		}
		if anyMutuallyExclusiveSibling(flags, f, func(o *pflag.Flag) bool {
			return explicit[o.Name] || (f.Deprecated != "" && o.Deprecated == "" && o.Changed)
		}) {
			return
		}
		//nolint:all
		flags.Set(f.Name, fmt.Sprintf("%v", c.Get(name)))
	}
	flags.VisitAll(func(f *pflag.Flag) {
		if f.Deprecated == "" {
			bind(f)
		}
	})
	flags.VisitAll(func(f *pflag.Flag) {
		if f.Deprecated != "" {
			bind(f)
		}
	})
}
