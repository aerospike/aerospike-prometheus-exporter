package config

import (
	"os"
	"strings"

	"github.com/BurntSushi/toml"

	aslog "github.com/aerospike/aerospike-client-go/v8/logger"
	"github.com/aerospike/aerospike-prometheus-exporter/internal/pkg/secretagent"
	log "github.com/sirupsen/logrus"
)

var Cfg Config

// DefaultCompletedJobsToKeep is how many of the newest COMPLETE backup and restore jobs are reported
// per namespace, and per restore kind, when completed_jobs_to_keep is not set in ape.toml.
const DefaultCompletedJobsToKeep = 3

// CompletedJobsToKeep returns completed_jobs_to_keep from ape.toml, or DefaultCompletedJobsToKeep when it
// is not set. It is a pointer in the config so that an explicit 0 (report no completed jobs) can be told
// apart from an unset value.
func (c *Config) CompletedJobsToKeep() int {
	if c.Aerospike.CompletedJobsToKeep == nil {
		return DefaultCompletedJobsToKeep
	}

	return *c.Aerospike.CompletedJobsToKeep
}

// Config represents the aerospike-prometheus-exporter configuration
type Config struct {
	Agent struct {
		OtelEnabled       bool `toml:"enable_open_telemetry"`
		PrometheusEnabled bool `toml:"enable_prometheus"`

		MetricLabels map[string]string `toml:"labels"`

		Timeout uint8 `toml:"timeout"`

		RefreshSystemStats bool   `toml:"refresh_system_stats"`
		CloudProvider      string `toml:"cloud_provider"`

		LogFile  string `toml:"log_file"`
		LogLevel string `toml:"log_level"`

		Bind              string `toml:"bind"`
		CertFile          string `toml:"cert_file"`
		KeyFile           string `toml:"key_file"`
		RootCA            string `toml:"root_ca"`
		KeyFilePassphrase string `toml:"key_file_passphrase"`
		TlsCipherSuites   string `toml:"tls_cipher_suites"`

		BasicAuthUsername string `toml:"basic_auth_username"`
		BasicAuthPassword string `toml:"basic_auth_password"`

		SecretAgent struct {
			Address           string `toml:"address"`
			Port              uint16 `toml:"port"`
			SocketPath        string `toml:"socket_path"`
			TLSName           string `toml:"tls_name"`
			CAFile            string `toml:"ca_file"`
			CertFile          string `toml:"cert_file"`
			KeyFile           string `toml:"key_file"`
			KeyFilePassphrase string `toml:"key_file_passphrase"`
			Timeout           uint16 `toml:"timeout"`
		} `toml:"SecretAgent"`

		Otel struct {
			ServiceName             string            `toml:"service_name"`
			Endpoint                string            `toml:"endpoint"` // DEPRECATED. Use grpc_endpoint
			GrpcEndpoint            string            `toml:"grpc_endpoint"`
			HttpEndpoint            string            `toml:"http_endpoint"`
			Headers                 map[string]string `toml:"headers"`
			PushInterval            uint8             `toml:"push_interval"`
			ServerStatFetchInterval uint8             `toml:"server_stat_fetch_interval"`
			CounterTemporality      string            `toml:"counter_temporality"`
			AllMetricsAsGauge       bool              `toml:"all_metrics_as_gauges"`
			MetricNamePrefix        string            `toml:"metric_name_prefix"`
			MetricContextSeparator  string            `toml:"metric_context_separator"`
			RenamedLabels           map[string]string `toml:"renamed_labels"`
		} `toml:"OpenTelemetry"`

		IsKubernetes      bool
		KubernetesPodName string
	} `toml:"Agent"`

	Aerospike struct {
		Host string `toml:"db_host"`
		Port uint16 `toml:"db_port"`

		CertFile          string `toml:"cert_file"`
		KeyFile           string `toml:"key_file"`
		KeyFilePassphrase string `toml:"key_file_passphrase"`
		NodeTLSName       string `toml:"node_tls_name"`
		RootCA            string `toml:"root_ca"`

		AuthMode string `toml:"auth_mode"`
		User     string `toml:"user"`
		Password string `toml:"password"`

		Timeout uint8 `toml:"timeout"`

		LatencyBucketsCount uint8 `toml:"latency_buckets_count"`

		// Order of context ( from observer.go) - namespace, set, latencies, node-stats, xdr, user, jobs, sindex
		// Namespace metrics allow/block
		NamespaceMetricsAllowlist []string `toml:"namespace_metrics_allowlist"`
		NamespaceMetricsBlocklist []string `toml:"namespace_metrics_blocklist"`

		NamespaceMetricsAllowlistEnabled bool

		// Set metrics allow/block
		SetMetricsAllowlist []string `toml:"set_metrics_allowlist"`
		SetMetricsBlocklist []string `toml:"set_metrics_blocklist"`

		SetMetricsAllowlistEnabled bool

		// Latencies metrics allow/block
		LatenciesMetricsAllowlist []string `toml:"latencies_metrics_allowlist"`
		LatenciesMetricsBlocklist []string `toml:"latencies_metrics_blocklist"`

		LatenciesMetricsAllowlistEnabled bool

		// knob to disable latencies metrics collection (for internal use only, will be deprecated)
		DisableLatenciesMetrics bool `toml:"disable_latencies_metrics"`

		// Node metrics allow/block
		NodeMetricsAllowlist []string `toml:"node_metrics_allowlist"`
		NodeMetricsBlocklist []string `toml:"node_metrics_blocklist"`

		NodeMetricsAllowlistEnabled bool

		// Xdr metrics allow/block
		XdrMetricsAllowlist []string `toml:"xdr_metrics_allowlist"`
		XdrMetricsBlocklist []string `toml:"xdr_metrics_blocklist"`

		XdrMetricsAllowlistEnabled bool

		// User metrics allow/block
		UserMetricsUsersAllowlist []string `toml:"user_metrics_users_allowlist"`
		UserMetricsUsersBlocklist []string `toml:"user_metrics_users_blocklist"`

		UserMetricsUsersAllowlistEnabled bool

		// Job metrics allow/block
		JobMetricsAllowlist []string `toml:"job_metrics_allowlist"`
		JobMetricsBlocklist []string `toml:"job_metrics_blocklist"`

		JobMetricsAllowlistEnabled bool

		// knob to disable job metrics collection (for internal use only, will be deprecated)
		DisableJobMetrics bool `toml:"disable_job_metrics"`

		// Sindex metrics allow/block
		SindexMetricsAllowlist []string `toml:"sindex_metrics_allowlist"`
		SindexMetricsBlocklist []string `toml:"sindex_metrics_blocklist"`

		SindexMetricsAllowlistEnabled bool

		// Backup metrics allow/block
		BackupMetricsAllowlist []string `toml:"backup_metrics_allowlist"`
		BackupMetricsBlocklist []string `toml:"backup_metrics_blocklist"`

		BackupMetricsAllowlistEnabled bool

		// Restore metrics allow/block
		RestoreMetricsAllowlist []string `toml:"restore_metrics_allowlist"`
		RestoreMetricsBlocklist []string `toml:"restore_metrics_blocklist"`

		RestoreMetricsAllowlistEnabled bool

		// Number of the newest COMPLETE backup and restore jobs reported per namespace, and per restore kind.
		// Jobs in any other state are always reported. Unset means DefaultCompletedJobsToKeep, 0 means none.
		CompletedJobsToKeep *int `toml:"completed_jobs_to_keep"`

		// knob to disable sindex metrics collection (for internal use only, will be deprecated)
		DisableSindexMetrics bool `toml:"disable_sindex_metrics"`

		// Tolerate older whitelist and blacklist configurations for a while
		NamespaceMetricsWhitelist []string `toml:"namespace_metrics_whitelist"`
		SetMetricsWhitelist       []string `toml:"set_metrics_whitelist"`
		NodeMetricsWhitelist      []string `toml:"node_metrics_whitelist"`
		XdrMetricsWhitelist       []string `toml:"xdr_metrics_whitelist"`

		NamespaceMetricsBlacklist []string `toml:"namespace_metrics_blacklist"`
		SetMetricsBlacklist       []string `toml:"set_metrics_blacklist"`
		NodeMetricsBlacklist      []string `toml:"node_metrics_blacklist"`
		XdrMetricsBlacklist       []string `toml:"xdr_metrics_blacklist"`

		IndexPressureStatsFetchInterval uint8 `toml:"index_pressure_stats_fetch_interval"`
	} `toml:"Aerospike"`

	LogFile *os.File
}

// Validate and update exporter configuration
func (c *Config) ValidateAndUpdate(md toml.MetaData) {

	if c.Agent.Bind == "" {
		c.Agent.Bind = ":9145"
	}

	if c.Agent.Timeout == 0 {
		c.Agent.Timeout = 5
	}

	if c.Aerospike.AuthMode == "" {
		c.Aerospike.AuthMode = "internal"
	}
	c.Aerospike.AuthMode = strings.ToLower(strings.TrimSpace(c.Aerospike.AuthMode))

	if c.Aerospike.Timeout == 0 {
		c.Aerospike.Timeout = 5
	}

	if len(c.Agent.Otel.ServiceName) == 0 {
		c.Agent.Otel.ServiceName = "aerospike-server-metrics-service"
	}

	if c.Agent.Otel.PushInterval == 0 {
		c.Agent.Otel.PushInterval = 60
	}

	if c.Agent.Otel.ServerStatFetchInterval == 0 {
		c.Agent.Otel.ServerStatFetchInterval = 15
	}

	if !md.IsDefined("Agent", "enable_prometheus") {
		log.Info("Defaulting to Prometheus Exporting mode")
		c.Agent.PrometheusEnabled = true
	}

	// key-file and cert-file either exist or not-exist together
	if len(c.Aerospike.KeyFile) == 0 && len(c.Aerospike.CertFile) > 0 {
		log.Fatal("In Aerospike section, key_file is not present")
	}

	if len(c.Aerospike.KeyFile) > 0 && len(c.Aerospike.CertFile) == 0 {
		log.Fatal("In Aerospike section, cert_file is not present")
	}

	// validate Aerospike root-ca and cert-file configs
	if len(c.Aerospike.RootCA) == 0 && len(c.Aerospike.CertFile) > 0 {
		log.Fatal("In Aerospike section, root_ca cannot be null when cert_file and key_file are configured")
	}

	if c.Agent.OtelEnabled {

		// not validation, if not defined default to true
		// Delta is default as many Datadog and Dynatrace customers. which accept only Delta's
		if !md.IsDefined("Agent", "OpenTelemetry", "counter_temporality") {
			c.Agent.Otel.CounterTemporality = "delta"
		}

		// not validation, if not defined default to true
		if !md.IsDefined("Agent", "OpenTelemetry", "all_metrics_as_gauges") {
			c.Agent.Otel.AllMetricsAsGauge = true
		}

		if !md.IsDefined("Agent", "OpenTelemetry", "metric_name_prefix") {
			c.Agent.Otel.MetricNamePrefix = "aerospike.server"
		}

		if !md.IsDefined("Agent", "OpenTelemetry", "metric_context_separator") {
			c.Agent.Otel.MetricContextSeparator = "period"
		}

		// if OTel renamed_labels are not configured, add default values
		if !md.IsDefined("Agent", "OpenTelemetry", "renamed_labels") {
			log.Debug("In OpenTelemetry section, renamed_labels are not configured, adding default values")

			c.Agent.Otel.RenamedLabels = make(map[string]string)
			c.Agent.Otel.RenamedLabels["cluster_name"] = "aerospike_cluster"
			c.Agent.Otel.RenamedLabels["service"] = "aerospike_service"
		}

		c.validateOtelConfigs()

	}

	// If both Prom and Otel are not enabled, then error out
	if !c.Agent.PrometheusEnabled && !c.Agent.OtelEnabled {
		log.Fatal("Atleast one of Prometheus or OpenTelemetry should be enabled")
	}

	if !md.IsDefined("Aerospike", "index_pressure_stats_fetch_interval") {
		log.Info("Defaulting to 10 minutes interval to fetch index pressure stats")
		c.Aerospike.IndexPressureStatsFetchInterval = 10
	}

	log.Infof("Index pressure stats fetch interval: %d minutes", c.Aerospike.IndexPressureStatsFetchInterval)

	if c.Aerospike.CompletedJobsToKeep != nil && *c.Aerospike.CompletedJobsToKeep < 0 {
		log.Warnf("In Aerospike section, completed_jobs_to_keep cannot be negative (%d), using the default of %d",
			*c.Aerospike.CompletedJobsToKeep, DefaultCompletedJobsToKeep)
		c.Aerospike.CompletedJobsToKeep = nil
	}

	log.Infof("Backup and restore: reporting the newest %d COMPLETE jobs per namespace, and per restore kind", c.CompletedJobsToKeep())
}

func (c *Config) validateOtelConfigs() {
	// validate Otel endpoint and grpc_endpoint configs
	if len(c.Agent.Otel.Endpoint) > 0 && len(c.Agent.Otel.GrpcEndpoint) > 0 {
		log.Fatal("In OpenTelemetry section, ONLY  endpoint or grpc_endpoint can be configured, not both")
	} else if len(c.Agent.Otel.Endpoint) > 0 {
		log.Warn("In OpenTelemetry section, endpoint is deprecated, use grpc_endpoint instead")
		log.Info("In OpenTelemetry section, endpoint configured will be used as grpc_endpoint")
		c.Agent.Otel.GrpcEndpoint = c.Agent.Otel.Endpoint
	}

	if len(c.Agent.Otel.GrpcEndpoint) > 0 && len(c.Agent.Otel.HttpEndpoint) > 0 {
		log.Fatal("In OpenTelemetry section, grpc_endpoint or http_endpoint can be configured, not both")
	} else if len(c.Agent.Otel.GrpcEndpoint) == 0 && len(c.Agent.Otel.HttpEndpoint) == 0 {
		log.Fatal("In OpenTelemetry section, Grpc or Http neither is configured")
	}

	// set configured values to lower-case
	c.Agent.Otel.MetricContextSeparator = strings.ToLower(c.Agent.Otel.MetricContextSeparator)
	c.Agent.Otel.CounterTemporality = strings.ToLower(c.Agent.Otel.CounterTemporality)

	if c.Agent.Otel.CounterTemporality != "delta" &&
		c.Agent.Otel.CounterTemporality != "cumulative" {

		log.Fatal("In OpenTelemetry section, counter_temporality must be either delta or cumulative")
	}

	if c.Agent.Otel.MetricContextSeparator != "period" &&
		c.Agent.Otel.MetricContextSeparator != "underscore" {

		log.Fatal("In OpenTelemetry section, metric_context_separator must be either period or underscore")
	}

}

func (c *Config) FetchCloudInfo(md toml.MetaData) {
	if !md.IsDefined("Agent", "cloud_provider") {
		return
	}

	if c.Agent.CloudProvider != "" && len(strings.Trim(c.Agent.CloudProvider, " ")) > 0 {
		cloudLabels := CollectCloudDetails()
		log.Debugf("Adding Cloud Info to Metric Labels %s", cloudLabels)

		if len(cloudLabels) == 0 {
			return
		}

		// labels is omitted from the toml when cloud_provider is set on its own.
		if c.Agent.MetricLabels == nil {
			c.Agent.MetricLabels = make(map[string]string)
		}

		for k, v := range cloudLabels {

			if len(v) == 0 {
				v = "null"
			}

			c.Agent.MetricLabels[k] = v
		}
	}
}

func (c *Config) FetchKubernetesInfo(md toml.MetaData) {
	// use kubectl to fetch required Kubernetes context and find the required Kubenetes environment variables
	envKubeServiceHost := os.Getenv("KUBERNETES_SERVICE_HOST")

	c.Agent.IsKubernetes = false

	if envKubeServiceHost != "" && len(strings.TrimSpace(envKubeServiceHost)) > 0 {
		c.Agent.IsKubernetes = true
		log.Info("Exporter is running in Kubernetes")

		// get host-name
		var err error
		c.Agent.KubernetesPodName, err = os.Hostname()

		if err != nil {
			log.Errorln(err)
			return
		}

	}
}

// SecretAgentConfigs returns the raw [Agent.SecretAgent] block for validation and client setup.
func (c *Config) SecretAgentConfigs() secretagent.RawConfig {
	settings := c.Agent.SecretAgent

	return secretagent.RawConfig{
		Address:           settings.Address,
		Port:              settings.Port,
		SocketPath:        settings.SocketPath,
		TLSName:           settings.TLSName,
		CAFile:            settings.CAFile,
		CertFile:          settings.CertFile,
		KeyFile:           settings.KeyFile,
		KeyFilePassphrase: settings.KeyFilePassphrase,
		TimeoutSeconds:    settings.Timeout,
	}
}

// Initialize exporter configuration
func InitConfig(configFile string) {
	// to print everything out regarding reading the config in app init
	log.SetLevel(log.DebugLevel)

	log.Infof("Loading configuration file %s", configFile)
	blob, err := os.ReadFile(configFile)

	if err != nil {
		log.Fatalln(err)
	}

	md, err := toml.Decode(string(blob), &Cfg)

	if err != nil {
		log.Fatalln(err)
	}

	initAllowlistAndBlocklistConfigs(md)

	Cfg.LogFile = setLogFile(Cfg.Agent.LogFile)

	aslog.Logger.SetLogger(log.StandardLogger())
	setLogLevel(Cfg.Agent.LogLevel)

	if _, err = secretagent.Parse(Cfg.SecretAgentConfigs()); err != nil {
		log.Fatalf("Invalid [Agent.SecretAgent] configuration: %s", err)
	}

	Cfg.ValidateAndUpdate(md)
	Cfg.FetchCloudInfo(md)

	Cfg.FetchKubernetesInfo(md)
}

// Set log file path
func setLogFile(filepath string) *os.File {
	if len(strings.TrimSpace(filepath)) > 0 {
		out, err := os.OpenFile(filepath, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0666)
		if err != nil {
			log.Fatalf("Error opening file: %v", err)
		}
		log.SetOutput(out)
		return out
	}

	return nil
}

// Set logging level
func setLogLevel(level string) {
	level = strings.ToLower(level)

	switch level {
	case "info":
		log.SetLevel(log.InfoLevel)
		aslog.Logger.SetLevel(aslog.INFO)
	case "warning", "warn":
		log.SetLevel(log.WarnLevel)
		aslog.Logger.SetLevel(aslog.WARNING)
	case "error", "err":
		log.SetLevel(log.ErrorLevel)
		aslog.Logger.SetLevel(aslog.ERR)
	case "debug":
		log.SetLevel(log.DebugLevel)
		aslog.Logger.SetLevel(aslog.DEBUG)
	case "trace":
		log.SetLevel(log.TraceLevel)
		aslog.Logger.SetLevel(aslog.DEBUG)
	default:
		log.SetLevel(log.InfoLevel)
		aslog.Logger.SetLevel(aslog.INFO)
	}
}

// Initialize Allowlist and Blocklist configurations
func initAllowlistAndBlocklistConfigs(md toml.MetaData) {
	// Initialize AllowlistEnabled config
	Cfg.Aerospike.NamespaceMetricsAllowlistEnabled = md.IsDefined("Aerospike", "namespace_metrics_allowlist")
	Cfg.Aerospike.SetMetricsAllowlistEnabled = md.IsDefined("Aerospike", "set_metrics_allowlist")
	Cfg.Aerospike.NodeMetricsAllowlistEnabled = md.IsDefined("Aerospike", "node_metrics_allowlist")
	Cfg.Aerospike.XdrMetricsAllowlistEnabled = md.IsDefined("Aerospike", "xdr_metrics_allowlist")
	Cfg.Aerospike.UserMetricsUsersAllowlistEnabled = md.IsDefined("Aerospike", "user_metrics_users_allowlist")
	Cfg.Aerospike.JobMetricsAllowlistEnabled = md.IsDefined("Aerospike", "job_metrics_allowlist")
	Cfg.Aerospike.SindexMetricsAllowlistEnabled = md.IsDefined("Aerospike", "sindex_metrics_allowlist")
	Cfg.Aerospike.LatenciesMetricsAllowlistEnabled = md.IsDefined("Aerospike", "latencies_metrics_allowlist")
	Cfg.Aerospike.BackupMetricsAllowlistEnabled = md.IsDefined("Aerospike", "backup_metrics_allowlist")
	Cfg.Aerospike.RestoreMetricsAllowlistEnabled = md.IsDefined("Aerospike", "restore_metrics_allowlist")

	// Tolerate older whitelist and blacklist configurations for a while.
	// If whitelist and blacklist configs are defined copy them into allowlist and blocklist.
	// Error out if both configurations are used at the same time.
	if md.IsDefined("Aerospike", "namespace_metrics_whitelist") {
		if Cfg.Aerospike.NamespaceMetricsAllowlistEnabled {
			log.Fatal("namespace_metrics_whitelist and namespace_metrics_allowlist are mutually exclusive!")
		}

		Cfg.Aerospike.NamespaceMetricsAllowlistEnabled = true
		Cfg.Aerospike.NamespaceMetricsAllowlist = Cfg.Aerospike.NamespaceMetricsWhitelist
	}

	if md.IsDefined("Aerospike", "set_metrics_whitelist") {
		if Cfg.Aerospike.SetMetricsAllowlistEnabled {
			log.Fatal("set_metrics_whitelist and set_metrics_allowlist are mutually exclusive!")
		}

		Cfg.Aerospike.SetMetricsAllowlistEnabled = true
		Cfg.Aerospike.SetMetricsAllowlist = Cfg.Aerospike.SetMetricsWhitelist
	}

	if md.IsDefined("Aerospike", "node_metrics_whitelist") {
		if Cfg.Aerospike.NodeMetricsAllowlistEnabled {
			log.Fatal("node_metrics_whitelist and node_metrics_allowlist are mutually exclusive!")
		}

		Cfg.Aerospike.NodeMetricsAllowlistEnabled = true
		Cfg.Aerospike.NodeMetricsAllowlist = Cfg.Aerospike.NodeMetricsWhitelist
	}

	if md.IsDefined("Aerospike", "xdr_metrics_whitelist") {
		if Cfg.Aerospike.XdrMetricsAllowlistEnabled {
			log.Fatal("xdr_metrics_whitelist and xdr_metrics_allowlist are mutually exclusive!")
		}

		Cfg.Aerospike.XdrMetricsAllowlistEnabled = true
		Cfg.Aerospike.XdrMetricsAllowlist = Cfg.Aerospike.XdrMetricsWhitelist
	}

	if md.IsDefined("Aerospike", "namespace_metrics_blacklist") {
		if len(Cfg.Aerospike.NamespaceMetricsBlocklist) > 0 {
			log.Fatal("namespace_metrics_blacklist and namespace_metrics_blocklist are mutually exclusive!")
		}

		Cfg.Aerospike.NamespaceMetricsBlocklist = Cfg.Aerospike.NamespaceMetricsBlacklist
	}

	if md.IsDefined("Aerospike", "set_metrics_blacklist") {
		if len(Cfg.Aerospike.SetMetricsBlocklist) > 0 {
			log.Fatal("set_metrics_blacklist and set_metrics_blocklist are mutually exclusive!")
		}

		Cfg.Aerospike.SetMetricsBlocklist = Cfg.Aerospike.SetMetricsBlacklist
	}

	if md.IsDefined("Aerospike", "node_metrics_blacklist") {
		if len(Cfg.Aerospike.NodeMetricsBlocklist) > 0 {
			log.Fatal("node_metrics_blacklist and node_metrics_blocklist are mutually exclusive!")
		}

		Cfg.Aerospike.NodeMetricsBlocklist = Cfg.Aerospike.NodeMetricsBlacklist
	}

	if md.IsDefined("Aerospike", "xdr_metrics_blacklist") {
		if len(Cfg.Aerospike.XdrMetricsBlocklist) > 0 {
			log.Fatal("xdr_metrics_blacklist and xdr_metrics_blocklist are mutually exclusive!")
		}

		Cfg.Aerospike.XdrMetricsBlocklist = Cfg.Aerospike.XdrMetricsBlacklist
	}
}
