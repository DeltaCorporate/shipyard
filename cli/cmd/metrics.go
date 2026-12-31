package cmd

import (
	"fmt"
	"log"
	"time"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/monitoring"
	"github.com/spf13/cobra"
)

var metricsCmd = &cobra.Command{
	Use:   "metrics [app-name]",
	Short: "Show detailed metrics for applications",
	Long: `Display detailed resource metrics for your deployed applications.

This command shows:
- Average and highest CPU, in percent of one core
- Average and highest memory, in MB
- Number of pods that are ready
- Response times of health checks

CPU and memory add up all the pods of an app: two pods that each use a full core
make 200%.

Examples:
  shipyard metrics                    # Show metrics for all apps
  shipyard metrics my-app             # Show metrics for specific app
  shipyard metrics --period 1h       # Show metrics for the last hour
  shipyard metrics --format table    # Display in table format`,
	Run: func(cmd *cobra.Command, args []string) {
		var appName string
		if len(args) > 0 {
			appName = args[0]
		}

		period, _ := cmd.Flags().GetDuration("period")
		format, _ := cmd.Flags().GetString("format")

		if err := runMetrics(appName, period, format); err != nil {
			log.Fatalf("Metrics command failed: %v", err)
		}
	},
}

func init() {
	metricsCmd.Flags().DurationP("period", "p", time.Hour, "Time period to show metrics for")
	metricsCmd.Flags().StringP("format", "f", "table", "Output format (table, json, csv)")
}

func runMetrics(appName string, period time.Duration, format string) error {
	// Initialize monitoring collector
	collector, err := monitoring.NewCollector()
	if err != nil {
		return fmt.Errorf("failed to initialize monitoring: %w", err)
	}
	defer collector.Close()

	// Get metrics for the specified period
	metrics, err := getMetricsForPeriod(collector.GetDB(), appName, period)
	if err != nil {
		return fmt.Errorf("failed to get metrics: %w", err)
	}

	// Display metrics based on format
	switch format {
	case "table":
		displayMetricsTable(metrics, appName, period)
	case "json":
		displayMetricsJSON(metrics)
	case "csv":
		displayMetricsCSV(metrics)
	default:
		return fmt.Errorf("unsupported format: %s", format)
	}

	return nil
}

// MetricsSummary represents aggregated metrics for an app, all its pods together
type MetricsSummary struct {
	AppName         string
	AvgCPU          float64 // percent of one core
	MaxCPU          float64
	AvgMemory       float64 // MB
	MaxMemory       float64
	PodCount        int
	AvgResponseTime float64
	DataPoints      int
	Period          time.Duration
}

func getMetricsForPeriod(db *database.DB, appName string, period time.Duration) ([]MetricsSummary, error) {
	var stored []database.AppMetricsSummary
	if appName != "" {
		summary, err := db.GetMetricsSummaryForApp(appName, period)
		if err != nil {
			return nil, fmt.Errorf("failed to get metrics for app %s: %w", appName, err)
		}
		stored = append(stored, *summary)
	} else {
		var err error
		if stored, err = db.GetMetricsSummaryForAllApps(period); err != nil {
			return nil, err
		}
	}

	var summaries []MetricsSummary
	for _, summary := range stored {
		var avgResponseTime float64
		if health, err := db.GetHealthSummary(summary.AppName, period); err == nil {
			avgResponseTime = health.AvgResponseTime
		}
		summaries = append(summaries, MetricsSummary{
			AppName:         summary.AppName,
			AvgCPU:          cpuPercent(summary.AvgCPU),
			MaxCPU:          cpuPercent(summary.MaxCPU),
			AvgMemory:       megabytes(summary.AvgMemory),
			MaxMemory:       megabytes(summary.MaxMemory),
			PodCount:        int(summary.PodCount),
			AvgResponseTime: avgResponseTime,
			DataPoints:      int(summary.DataPoints),
			Period:          period,
		})
	}
	return summaries, nil
}

// cpuPercent converts millicores to percent of one core.
func cpuPercent(millicores float64) float64 { return millicores / 10 }

func megabytes(bytes float64) float64 { return bytes / (1024 * 1024) }

func displayMetricsTable(metrics []MetricsSummary, appName string, period time.Duration) {
	if len(metrics) == 0 {
		fmt.Println("📊 No metrics found for the specified criteria")
		return
	}

	title := fmt.Sprintf("📊 Application Metrics (Last %v)", period)
	if appName != "" {
		title = fmt.Sprintf("📊 Metrics for %s (Last %v)", appName, period)
	}

	fmt.Println(title)
	fmt.Println("=" + fmt.Sprintf("%*s", len(title)-1, ""))
	fmt.Println()

	// Header
	fmt.Printf("┌%-15s┬%-10s┬%-10s┬%-12s┬%-12s┬%-8s┬%-12s┐\n",
		"───────────────", "──────────", "──────────", "────────────", "────────────", "────────", "────────────")
	fmt.Printf("│%-15s│%-10s│%-10s│%-12s│%-12s│%-8s│%-12s│\n",
		"APP NAME", "AVG CPU%", "MAX CPU%", "AVG MEM(MB)", "MAX MEM(MB)", "PODS", "AVG RESP(ms)")
	fmt.Printf("├%-15s┼%-10s┼%-10s┼%-12s┼%-12s┼%-8s┼%-12s┤\n",
		"───────────────", "──────────", "──────────", "────────────", "────────────", "────────", "────────────")

	// Data rows
	for _, metric := range metrics {
		if metric.DataPoints == 0 {
			fmt.Printf("│%-15s│%-10s│%-10s│%-12s│%-12s│%-8s│%-12s│\n",
				truncateString(metric.AppName, 15), "N/A", "N/A", "N/A", "N/A", "N/A", "N/A")
			continue
		}
		fmt.Printf("│%-15s│%-10.1f│%-10.1f│%-12.1f│%-12.1f│%-8d│%-12.1f│\n",
			truncateString(metric.AppName, 15),
			metric.AvgCPU,
			metric.MaxCPU,
			metric.AvgMemory,
			metric.MaxMemory,
			metric.PodCount,
			metric.AvgResponseTime,
		)
	}

	fmt.Printf("└%-15s┴%-10s┴%-10s┴%-12s┴%-12s┴%-8s┴%-12s┘\n",
		"───────────────", "──────────", "──────────", "────────────", "────────────", "────────", "────────────")

	fmt.Printf("\nCPU: 100%% is one full core. CPU and memory add up all the pods of the app.\n")
	fmt.Printf("💡 Tip: Use 'shipyard monitor' for real-time monitoring\n")
}

func displayMetricsJSON(metrics []MetricsSummary) {
	fmt.Printf("{\n  \"metrics\": [\n")
	for i, metric := range metrics {
		comma := ","
		if i == len(metrics)-1 {
			comma = ""
		}
		fmt.Printf(`    {
      "app_name": "%s",
      "avg_cpu_percent": %.1f,
      "max_cpu_percent": %.1f,
      "avg_memory_mb": %.1f,
      "max_memory_mb": %.1f,
      "pod_count": %d,
      "avg_response_time_ms": %.1f,
      "data_points": %d,
      "period_seconds": %.0f
    }%s
`, metric.AppName, metric.AvgCPU, metric.MaxCPU, metric.AvgMemory, metric.MaxMemory,
			metric.PodCount, metric.AvgResponseTime, metric.DataPoints, metric.Period.Seconds(), comma)
	}
	fmt.Printf("  ]\n}\n")
}

func displayMetricsCSV(metrics []MetricsSummary) {
	fmt.Println("app_name,avg_cpu_percent,max_cpu_percent,avg_memory_mb,max_memory_mb,pod_count,avg_response_time_ms,data_points,period_seconds")
	for _, metric := range metrics {
		fmt.Printf("%s,%.1f,%.1f,%.1f,%.1f,%d,%.1f,%d,%.0f\n",
			metric.AppName, metric.AvgCPU, metric.MaxCPU, metric.AvgMemory, metric.MaxMemory,
			metric.PodCount, metric.AvgResponseTime, metric.DataPoints, metric.Period.Seconds())
	}
}
