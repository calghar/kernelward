package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/tetragon-mcp/server/pkg/config"
	"github.com/tetragon-mcp/server/pkg/mcp"
	"github.com/tetragon-mcp/server/pkg/tetragon"
)

var (
	cfgFile string
	cfg     *config.Config
	logger  *logrus.Logger
)

var rootCmd = &cobra.Command{
	Use:   "tetragon-mcp",
	Short: "MCP server for Tetragon observability data",
	Long: `A Model Context Protocol (MCP) server that exposes Tetragon's 
kernel-level security observability data to AI models for analysis and decision-making.`,
	PreRunE: func(cmd *cobra.Command, args []string) error {
		return initConfig()
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		return runServer()
	},
}

func init() {
	logger = logrus.New()
	logger.SetFormatter(&logrus.TextFormatter{
		FullTimestamp: true,
	})

	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.tetragon-mcp.yaml)")
	rootCmd.PersistentFlags().String("tetragon-address", "localhost:54321", "Tetragon gRPC address (deprecated, use config file)")
	rootCmd.PersistentFlags().String("mcp-address", ":8080", "MCP server listen address")
	rootCmd.PersistentFlags().String("log-level", "info", "Log level (debug, info, warn, error)")
	rootCmd.PersistentFlags().Int("event-buffer-size", 1000, "Size of the event buffer")
	rootCmd.PersistentFlags().Duration("event-retention", 300, "Event retention duration in seconds")
	rootCmd.PersistentFlags().Bool("stdio", false, "Run MCP server in stdio mode for")

	_ = viper.BindPFlag("legacy.tetragon_address", rootCmd.PersistentFlags().Lookup("tetragon-address"))
	_ = viper.BindPFlag("mcp.address", rootCmd.PersistentFlags().Lookup("mcp-address"))
	_ = viper.BindPFlag("log.level", rootCmd.PersistentFlags().Lookup("log-level"))
	_ = viper.BindPFlag("events.buffer_size", rootCmd.PersistentFlags().Lookup("event-buffer-size"))
	_ = viper.BindPFlag("events.retention_seconds", rootCmd.PersistentFlags().Lookup("event-retention"))
	_ = viper.BindPFlag("stdio", rootCmd.PersistentFlags().Lookup("stdio"))
}

func initConfig() error {
	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("failed to get home directory: %w", err)
		}

		viper.AddConfigPath(home)
		viper.SetConfigType("yaml")
		viper.SetConfigName(".tetragon-mcp")
	}

	viper.SetEnvPrefix("TETRAGON_MCP")
	viper.AutomaticEnv()

	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return fmt.Errorf("failed to read config file: %w", err)
		}
	}

	// Start with default configuration
	defaultCfg := config.NewDefaultConfig()
	cfg = defaultCfg
	if err := viper.Unmarshal(cfg); err != nil {
		return fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// Handle backward compatibility for legacy single tetragon address
	if legacyAddr := viper.GetString("legacy.tetragon_address"); legacyAddr != "" && len(cfg.Clusters) == 0 {
		cfg.Clusters = []config.ClusterConfig{
			{
				Name:     "default",
				Address:  legacyAddr,
				Timeout:  30 * time.Second,
				Priority: 1,
				Auth: config.AuthConfig{
					Type: "none",
				},
				Labels: map[string]string{
					"cluster": "default",
				},
			},
		}
	}

	// Validation
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}

	// Set log level
	level, err := logrus.ParseLevel(cfg.Log.Level)
	if err != nil {
		return fmt.Errorf("invalid log level %s: %w", cfg.Log.Level, err)
	}
	logger.SetLevel(level)

	return nil
}

func runServer() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Check if running in stdio mode
	stdioMode := viper.GetBool("stdio")

	multiClient, err := tetragon.NewMultiClusterClient(cfg.Clusters, logger)
	if err != nil {
		return fmt.Errorf("failed to create multi-cluster Tetragon client: %w", err)
	}
	defer multiClient.Close()

	eventStore := tetragon.NewEventStore(cfg.Events.BufferSize, cfg.Events.RetentionTime)

	collector := tetragon.NewEventCollector(multiClient, eventStore, logger)

	go func() {
		if err := collector.Start(ctx); err != nil {
			logger.WithError(err).Error("Event collector failed")
			cancel()
		}
	}()

	connectedClusters := multiClient.GetConnectedClusters()
	logger.WithFields(logrus.Fields{
		"connected_clusters": connectedClusters,
		"stdio_mode":         stdioMode,
	}).Info("Tetragon MCP server starting")

	if stdioMode {
		logger.Info("Running in stdio mode")
		return mcp.StartStdio(ctx, eventStore, logger)
	} else {
		// Run in HTTP mode
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

		mcpServer, err := mcp.NewServerWithConfig(cfg.MCP.Address, eventStore, logger, &cfg.MCP.Security)
		if err != nil {
			return fmt.Errorf("failed to create MCP server: %w", err)
		}

		go func() {
			if err := mcpServer.Start(ctx); err != nil {
				logger.WithError(err).Error("MCP server failed")
				cancel()
			}
		}()

		logger.WithField("mcp_address", cfg.MCP.Address).Info("HTTP MCP server started")

		select {
		case <-sigChan:
			logger.Info("Shutdown signal received")
		case <-ctx.Done():
			logger.Info("Context cancelled")
		}

		logger.Info("Shutting down server...")
		cancel()
		return nil
	}
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		logger.WithError(err).Error("Failed to execute command")
		os.Exit(1)
	}
}
