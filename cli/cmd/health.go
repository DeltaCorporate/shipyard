package cmd

import (
	"fmt"
	"log"
	"time"

	"github.com/shipyard/cli/pkg/monitoring"
	"github.com/spf13/cobra"
)

var healthCmd = &cobra.Command{
	Use:   "health [app-name]",
	Short: "Check health status of applications",
	Long: `Check the health status of your deployed applications.

This command shows:
- HTTP health check results
- Pod readiness status
- Service availability
- Recent health check history

Examples:
  shipyard health                     # Check health of all apps
  shipyard health my-app              # Check health of specific app
  shipyard health --watch            # Watch health status continuously
  shipyard health --history 1h       # Show health history for last hour`,
	Run: func(cmd *cobra.Command, args []string) {
		var appName string
		if len(args) > 0 {
			appName = args[0]
		}

		watch, _ := cmd.Flags().GetBool("watch")
		history, _ := cmd.Flags().GetDuration("history")

		if err := runHealth(appName, watch, history); err != nil {
			log.Fatalf("Health command failed: %v", err)
		}
	},
}

func init() {
	healthCmd.Flags().BoolP("watch", "w", false, "Watch health status continuously")
	healthCmd.Flags().DurationP("history", "t", 0, "Show health check history for specified duration")
}

func runHealth(appName string, watch bool, history time.Duration) error {
	// Initialize monitoring collector
	collector, err := monitoring.NewCollector()
	if err != nil {
		return fmt.Errorf("failed to initialize monitoring: %w", err)
	}
	defer collector.Close()

	if watch {
		return runHealthWatch(collector, appName)
	}

	if history > 0 {
		return showHealthHistory(collector, appName, history)
	}

	return showCurrentHealth(collector, appName)
}

func showCurrentHealth(collector *monitoring.Collector, appName string) error {
	healthChecks, err := getCurrentHealthChecks(collector, appName)
	if err != nil {
		return fmt.Errorf("failed to get health checks: %w", err)
	}

	displayHealthTable(healthChecks, appName)
	return nil
}

func runHealthWatch(collector *monitoring.Collector, appName string) error {
	fmt.Printf("🔍 Watching health status (press Ctrl+C to stop)\n")
	fmt.Println()

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	// Initial check
	if err := showCurrentHealth(collector, appName); err != nil {
		return err
	}

	for {
		select {
		case <-ticker.C:
			fmt.Print("\033[2J\033[H") // Clear screen
			fmt.Printf("🔍 Health Status - %s (auto-refresh: 10s)\n\n", time.Now().Format("15:04:05"))
			if err := showCurrentHealth(collector, appName); err != nil {
				fmt.Printf("Error: %v\n", err)
			}
		}
	}
}

func showHealthHistory(collector *monitoring.Collector, appName string, duration time.Duration) error {
	history, err := getHealthHistory(collector, appName, duration)
	if err != nil {
		return fmt.Errorf("failed to get health history: %w", err)
	}

	displayHealthHistory(history, appName, duration)
	return nil
}

// HealthCheckResult represents a health check result
type HealthCheckResult struct {
	AppName      string
	Endpoint     string
	Status       string
	StatusCode   int
	ResponseTime int
	ErrorMessage string
	LastCheck    time.Time
	Uptime       float64
	Checks       int64 // that the uptime counts
}

// HealthHistoryItem represents a historical health check
type HealthHistoryItem struct {
	AppName      string
	Endpoint     string
	Status       string
	StatusCode   int
	ResponseTime int
	CheckedAt    time.Time
}

func getCurrentHealthChecks(collector *monitoring.Collector, appName string) ([]HealthCheckResult, error) {
	db := collector.GetDB()
	var results []HealthCheckResult

	if appName != "" {
		// Get health summary for specific app
		summary, err := db.GetHealthSummary(appName, 24*time.Hour)
		if err != nil {
			return nil, fmt.Errorf("failed to get health summary for %s: %w", appName, err)
		}

		latestCheck, err := db.GetLatestHealthCheck(appName)

		result := HealthCheckResult{
			AppName:      summary.AppName,
			Endpoint:     "-",
			Status:       "unknown",
			ResponseTime: int(summary.AvgResponseTime),
			LastCheck:    summary.LastCheckTime,
			Uptime:       summary.HealthPercentage,
			Checks:       summary.TotalChecks,
		}

		if err == nil {
			result.Endpoint = latestCheck.Endpoint
			result.Status = latestCheck.Status
			if latestCheck.StatusCode != nil {
				result.StatusCode = *latestCheck.StatusCode
			}
			if latestCheck.ResponseTime != nil {
				result.ResponseTime = *latestCheck.ResponseTime
			}
			result.ErrorMessage = latestCheck.ErrorMessage
			result.LastCheck = latestCheck.CheckedAt
		}

		results = append(results, result)
	} else {
		// Get health summaries for all apps
		summaries, err := db.GetHealthSummaryForAllApps(24 * time.Hour)
		if err != nil {
			return nil, fmt.Errorf("failed to get health summaries: %w", err)
		}

		for _, summary := range summaries {
			latestCheck, err := db.GetLatestHealthCheck(summary.AppName)

			result := HealthCheckResult{
				AppName:      summary.AppName,
				Endpoint:     "-",
				Status:       summary.LastCheckStatus,
				ResponseTime: int(summary.AvgResponseTime),
				LastCheck:    summary.LastCheckTime,
				Uptime:       summary.HealthPercentage,
				Checks:       summary.TotalChecks,
			}

			if err == nil {
				result.Endpoint = latestCheck.Endpoint
				result.Status = latestCheck.Status
				if latestCheck.StatusCode != nil {
					result.StatusCode = *latestCheck.StatusCode
				}
				if latestCheck.ResponseTime != nil {
					result.ResponseTime = *latestCheck.ResponseTime
				}
				result.ErrorMessage = latestCheck.ErrorMessage
				result.LastCheck = latestCheck.CheckedAt
			}

			results = append(results, result)
		}
	}

	return results, nil
}

func getHealthHistory(collector *monitoring.Collector, appName string, duration time.Duration) ([]HealthHistoryItem, error) {
	db := collector.GetDB()

	// Get health check history from database
	checks, err := db.GetHealthCheckHistory(appName, duration)
	if err != nil {
		return nil, fmt.Errorf("failed to get health check history: %w", err)
	}

	var history []HealthHistoryItem
	for _, check := range checks {
		item := HealthHistoryItem{
			AppName:      appName,
			Endpoint:     check.Endpoint,
			Status:       check.Status,
			StatusCode:   0,
			ResponseTime: 0,
			CheckedAt:    check.CheckedAt,
		}

		if check.StatusCode != nil {
			item.StatusCode = *check.StatusCode
		}
		if check.ResponseTime != nil {
			item.ResponseTime = *check.ResponseTime
		}

		history = append(history, item)
	}

	return history, nil
}

func displayHealthTable(results []HealthCheckResult, appName string) {
	if len(results) == 0 {
		fmt.Println("🏥 No health check data found")
		return
	}

	title := "🏥 Application Health Status"
	if appName != "" {
		title = fmt.Sprintf("🏥 Health Status for %s", appName)
	}

	fmt.Println(title)
	fmt.Println("=" + fmt.Sprintf("%*s", len(title)-1, ""))
	fmt.Println()

	// Header
	fmt.Printf("┌%-15s┬%-12s┬%-10s┬%-6s┬%-12s┬%-8s┬%-12s┐\n",
		"───────────────", "────────────", "──────────", "──────", "────────────", "────────", "────────────")
	fmt.Printf("│%-15s│%-12s│%-10s│%-6s│%-12s│%-8s│%-12s│\n",
		"APP NAME", "ENDPOINT", "STATUS", "CODE", "RESP TIME", "UPTIME", "LAST CHECK")
	fmt.Printf("├%-15s┼%-12s┼%-10s┼%-6s┼%-12s┼%-8s┼%-12s┤\n",
		"───────────────", "────────────", "──────────", "──────", "────────────", "────────", "────────────")

	// Data rows
	for _, result := range results {
		if result.LastCheck.IsZero() {
			fmt.Printf("│%-15s│%-12s│%s %-8s│%-6s│%-12s│%-8s│%-12s│\n",
				truncateString(result.AppName, 15), "-", "⚪", "unknown", "-", "-", "-", "never")
			continue
		}
		statusIcon := "🟢"
		statusText := result.Status
		if result.Status != "healthy" {
			statusIcon = "🔴"
		}

		responseTimeStr := fmt.Sprintf("%dms", result.ResponseTime)
		uptimeStr := "N/A" // the last check is older than a day
		if result.Checks > 0 {
			uptimeStr = fmt.Sprintf("%.1f%%", result.Uptime)
		}
		lastCheckStr := formatTimeAgo(result.LastCheck)

		fmt.Printf("│%-15s│%-12s│%s %-8s│%-6d│%-12s│%-8s│%-12s│\n",
			truncateString(result.AppName, 15),
			truncateString(result.Endpoint, 12),
			statusIcon,
			truncateString(statusText, 7),
			result.StatusCode,
			responseTimeStr,
			uptimeStr,
			lastCheckStr,
		)

		// Show error message if available
		if result.ErrorMessage != "" {
			fmt.Printf("│%-15s│%-12s│%-10s│%-6s│%-12s│%-8s│%-12s│\n",
				"", "", fmt.Sprintf("└─ %s", truncateString(result.ErrorMessage, 45)), "", "", "", "")
		}
	}

	fmt.Printf("└%-15s┴%-12s┴%-10s┴%-6s┴%-12s┴%-8s┴%-12s┘\n",
		"───────────────", "────────────", "──────────", "──────", "────────────", "────────", "────────────")

	fmt.Printf("\n💡 Tip: Use --watch to monitor health continuously\n")
}

func displayHealthHistory(history []HealthHistoryItem, appName string, duration time.Duration) {
	if len(history) == 0 {
		fmt.Printf("🏥 No health history found for the last %v\n", duration)
		return
	}

	title := fmt.Sprintf("🏥 Health History (Last %v)", duration)
	if appName != "" {
		title = fmt.Sprintf("🏥 Health History for %s (Last %v)", appName, duration)
	}

	fmt.Println(title)
	fmt.Println("=" + fmt.Sprintf("%*s", len(title)-1, ""))
	fmt.Println()

	// Header
	fmt.Printf("┌%-20s┬%-10s┬%-6s┬%-12s┬%-12s┐\n",
		"────────────────────", "──────────", "──────", "────────────", "────────────")
	fmt.Printf("│%-20s│%-10s│%-6s│%-12s│%-12s│\n",
		"TIMESTAMP", "STATUS", "CODE", "RESP TIME", "ENDPOINT")
	fmt.Printf("├%-20s┼%-10s┼%-6s┼%-12s┼%-12s┤\n",
		"────────────────────", "──────────", "──────", "────────────", "────────────")

	// Data rows
	for _, item := range history {
		statusIcon := "🟢"
		if item.Status != "healthy" {
			statusIcon = "🔴"
		}

		timestampStr := item.CheckedAt.Format("15:04:05 Jan 02")
		responseTimeStr := fmt.Sprintf("%dms", item.ResponseTime)

		fmt.Printf("│%-20s│%s %-8s│%-6d│%-12s│%-12s│\n",
			timestampStr,
			statusIcon,
			truncateString(item.Status, 7),
			item.StatusCode,
			responseTimeStr,
			truncateString(item.Endpoint, 12),
		)
	}

	fmt.Printf("└%-20s┴%-10s┴%-6s┴%-12s┴%-12s┘\n",
		"────────────────────", "──────────", "──────", "────────────", "────────────")

	// Calculate success rate
	healthyCount := 0
	for _, item := range history {
		if item.Status == "healthy" {
			healthyCount++
		}
	}
	successRate := float64(healthyCount) / float64(len(history)) * 100

	fmt.Printf("\n📊 Success Rate: %.1f%% (%d/%d checks successful)\n", successRate, healthyCount, len(history))
}

func formatTimeAgo(t time.Time) string {
	diff := time.Since(t)

	if diff < time.Minute {
		return fmt.Sprintf("%ds ago", int(diff.Seconds()))
	} else if diff < time.Hour {
		return fmt.Sprintf("%dm ago", int(diff.Minutes()))
	} else if diff < 24*time.Hour {
		return fmt.Sprintf("%dh ago", int(diff.Hours()))
	} else {
		return fmt.Sprintf("%dd ago", int(diff.Hours()/24))
	}
}
