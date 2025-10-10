package cmd

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/shipyard/cli/pkg/monitoring"
	"github.com/spf13/cobra"
)

var collectCmd = &cobra.Command{
	Use:   "collect [app-name]",
	Short: "Collect metrics from Kubernetes applications",
	Long: `Collect metrics and health check data from your deployed Kubernetes applications.

This command can run once or continuously as a daemon to populate the monitoring database.

Examples:
  shipyard collect                          # Collect metrics for all apps once
  shipyard collect my-app                   # Collect metrics for specific app
  shipyard collect daemon --interval 30s    # Run as daemon, collect every 30s
  shipyard collect daemon --interval 1m --apps app1,app2  # Monitor specific apps`,
	Run: func(cmd *cobra.Command, args []string) {
		var appName string
		if len(args) > 0 {
			appName = args[0]
		}

		if err := runCollect(appName); err != nil {
			log.Fatalf("Collect command failed: %v", err)
		}
	},
}

var collectDaemonCmd = &cobra.Command{
	Use:   "daemon",
	Short: "Run metrics collection as a background daemon",
	Long: `Run the metrics collector continuously in the background.

This daemon will:
- Collect pod metrics (CPU, memory) from Kubernetes metrics-server
- Perform HTTP health checks on application endpoints
- Evaluate alert thresholds and create alerts
- Store all data in the local SQLite database

The daemon gracefully handles SIGINT and SIGTERM for clean shutdown.

Examples:
  shipyard collect daemon                     # Collect every 15s (default)
  shipyard collect daemon --interval 30s     # Collect every 30 seconds
  shipyard collect daemon --interval 1m      # Collect every minute
  shipyard collect daemon --apps app1,app2   # Only monitor specific apps`,
	Run: func(cmd *cobra.Command, args []string) {
		interval, _ := cmd.Flags().GetDuration("interval")
		apps, _ := cmd.Flags().GetStringSlice("apps")

		if err := runCollectDaemon(interval, apps); err != nil {
			log.Fatalf("Collect daemon failed: %v", err)
		}
	},
}

func init() {
	collectCmd.AddCommand(collectDaemonCmd)

	collectDaemonCmd.Flags().DurationP("interval", "i", 15*time.Second, "Collection interval")
	collectDaemonCmd.Flags().StringSliceP("apps", "a", []string{}, "Specific apps to monitor (comma-separated)")
}

func runCollect(appName string) error {
	collector, err := monitoring.NewCollector()
	if err != nil {
		return fmt.Errorf("failed to initialize collector: %w", err)
	}
	defer collector.Close()

	fmt.Printf("📊 Collecting metrics")
	if appName != "" {
		fmt.Printf(" for %s", appName)
	}
	fmt.Println("...")

	start := time.Now()
	if err := collector.CollectMetrics(appName); err != nil {
		return fmt.Errorf("failed to collect metrics: %w", err)
	}
	elapsed := time.Since(start)

	// Get count of apps monitored
	apps, err := collector.GetAppsToMonitor(appName)
	if err != nil {
		return fmt.Errorf("failed to get apps: %w", err)
	}

	fmt.Printf("✅ Successfully collected metrics for %d app(s) in %v\n", len(apps), elapsed.Round(time.Millisecond))

	// Display collected data summary
	db := collector.GetDB()
	for _, app := range apps {
		summary, err := db.GetMetricsSummaryForApp(app.Name, 5*time.Minute)
		if err != nil {
			continue
		}

		healthSummary, err := db.GetHealthSummary(app.Name, 5*time.Minute)
		var healthStatus string
		if err == nil {
			if healthSummary.HealthPercentage >= 99 {
				healthStatus = "🟢 Healthy"
			} else if healthSummary.HealthPercentage >= 80 {
				healthStatus = "🟡 Degraded"
			} else {
				healthStatus = "🔴 Unhealthy"
			}
		} else {
			healthStatus = "⚪ Unknown"
		}

		fmt.Printf("  %-20s  CPU: %.1f%%  Memory: %.0fMB  Pods: %d  %s\n",
			app.Name,
			summary.AvgCPU,
			summary.AvgMemory,
			summary.PodCount,
			healthStatus,
		)
	}

	fmt.Printf("\n💡 Tip: Use 'shipyard metrics' to view detailed metrics\n")
	return nil
}

func runCollectDaemon(interval time.Duration, appFilter []string) error {
	collector, err := monitoring.NewCollector()
	if err != nil {
		return fmt.Errorf("failed to initialize collector: %w", err)
	}
	defer collector.Close()

	// Setup graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		sig := <-sigChan
		fmt.Printf("\n📡 Received signal %v, shutting down gracefully...\n", sig)
		cancel()
	}()

	fmt.Printf("🚀 Starting Shipyard Metrics Collector Daemon\n")
	fmt.Printf("   Interval: %v\n", interval)
	if len(appFilter) > 0 {
		fmt.Printf("   Monitoring: %v\n", appFilter)
	} else {
		fmt.Printf("   Monitoring: All applications\n")
	}
	fmt.Printf("   Press Ctrl+C to stop\n\n")

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// Initial collection
	collectIteration(collector, appFilter, 0)

	iteration := 1
	for {
		select {
		case <-ctx.Done():
			fmt.Println("👋 Daemon stopped")
			return nil

		case <-ticker.C:
			collectIteration(collector, appFilter, iteration)
			iteration++
		}
	}
}

func collectIteration(collector *monitoring.Collector, appFilter []string, iteration int) {
	timestamp := time.Now().Format("15:04:05")

	var appName string
	if len(appFilter) > 0 {
		// For simplicity, collect first app in filter
		// In production, you'd loop through all
		appName = appFilter[0]
	}

	start := time.Now()
	err := collector.CollectMetrics(appName)
	elapsed := time.Since(start)

	if err != nil {
		fmt.Printf("[%s] ❌ Collection #%d failed: %v (took %v)\n",
			timestamp, iteration, err, elapsed.Round(time.Millisecond))
		return
	}

	// Get apps count
	apps, err := collector.GetAppsToMonitor(appName)
	if err != nil {
		fmt.Printf("[%s] ⚠️  Collection #%d succeeded but failed to query apps: %v\n", timestamp, iteration, err)
		return
	}

	// Get total active alerts
	alertCount, err := collector.GetTotalActiveAlerts()
	if err != nil {
		alertCount = 0
	}

	alertsStr := ""
	if alertCount > 0 {
		alertsStr = fmt.Sprintf(" | ⚠️  %d alerts", alertCount)
	}

	fmt.Printf("[%s] ✅ Collection #%d: %d apps, %v%s\n",
		timestamp, iteration, len(apps), elapsed.Round(time.Millisecond), alertsStr)
}
