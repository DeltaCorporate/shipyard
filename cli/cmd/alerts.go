package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/monitoring"
	"github.com/spf13/cobra"
)

const alertsHint = "Alerts are only checked while 'shipyard collect' or 'shipyard monitor' runs."

var alertsCmd = &cobra.Command{
	Use:   "alerts",
	Short: "Show and resolve application alerts",
	Long: `Show the alerts raised by 'shipyard collect' and 'shipyard monitor'.

Examples:
  shipyard alerts                      # List active alerts
  shipyard alerts list my-app          # Active alerts of one app
  shipyard alerts history --period 48h # Alerts of the last two days
  shipyard alerts resolve 123          # Resolve alert 123
  shipyard alerts config my-app        # Show the thresholds of an app`,
	Args: cobra.NoArgs,
	Run:  runAlertsList,
}

var alertsListCmd = &cobra.Command{
	Use:   "list [app-name]",
	Short: "List active alerts",
	Args:  cobra.MaximumNArgs(1),
	Run:   runAlertsList,
}

var alertsHistoryCmd = &cobra.Command{
	Use:   "history [app-name]",
	Short: "Show the alerts of a period, resolved ones included",
	Args:  cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		period, _ := cmd.Flags().GetDuration("period")
		withAlerts(func(db *database.DB) error {
			alerts, err := alertHistory(db, firstArg(args), time.Now().Add(-period))
			if err != nil {
				return err
			}
			return printAlerts(cmd, alerts, fmt.Sprintf("No alerts in the last %v. %s", period, alertsHint))
		})
	},
}

var alertsResolveCmd = &cobra.Command{
	Use:   "resolve <id>",
	Short: "Resolve an alert",
	Long:  "Resolve an alert. It comes back at the next check if the app is still above the threshold.",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			log.Fatalf("%q is not an alert ID: see shipyard alerts list", args[0])
		}
		withAlerts(func(db *database.DB) error {
			if err := db.ResolveAlert(id); err != nil {
				return err
			}
			fmt.Printf("✅ Alert %d resolved\n", id)
			return nil
		})
	},
}

var alertsConfigCmd = &cobra.Command{
	Use:   "config <app-name>",
	Short: "Show the alert thresholds of an app",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		withAlerts(func(db *database.DB) error {
			cpu, err := monitoring.CPUThreshold(db, args[0])
			if err != nil {
				return err
			}
			fmt.Printf("Alert thresholds of %s, for one pod:\n", args[0])
			fmt.Printf("  CPU:    %.0f%% of one core\n", cpu)
			fmt.Printf("  Memory: %d MB (same for every app)\n", monitoring.MemoryThresholdMB)
			return nil
		})
	},
}

func init() {
	alertsCmd.PersistentFlags().StringP("format", "f", "table", "Output format of lists (table, json)")
	alertsHistoryCmd.Flags().DurationP("period", "p", 24*time.Hour, "Period to show, such as 48h")
	for _, cmd := range []*cobra.Command{alertsCmd, alertsListCmd} {
		cmd.Flags().BoolP("active", "a", true, "")
		_ = cmd.Flags().MarkHidden("active") // the list only has active alerts
	}
	alertsCmd.AddCommand(alertsListCmd, alertsHistoryCmd, alertsResolveCmd, alertsConfigCmd)
}

func runAlertsList(cmd *cobra.Command, args []string) {
	withAlerts(func(db *database.DB) error {
		alerts, err := db.GetAlerts(firstArg(args), true)
		if err != nil {
			return err
		}
		return printAlerts(cmd, alerts, "No active alerts. "+alertsHint)
	})
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// withAlerts gives the database: alerts do not need the cluster.
func withAlerts(run func(*database.DB) error) {
	db, err := database.NewDB()
	if err == nil {
		err = run(db)
		db.Close()
	}
	if err != nil {
		log.Fatalf("Alerts command failed: %v", err)
	}
}

// alertHistory returns the alerts that were active at some point since a time.
func alertHistory(db *database.DB, appName string, since time.Time) ([]database.AppAlert, error) {
	alerts, err := db.GetAlerts(appName, false)
	var recent []database.AppAlert
	for _, alert := range alerts {
		if alert.ResolvedAt == nil || alert.ResolvedAt.After(since) {
			recent = append(recent, alert)
		}
	}
	return recent, err
}

func printAlerts(cmd *cobra.Command, alerts []database.AppAlert, empty string) error {
	format, _ := cmd.Flags().GetString("format")
	switch format {
	case "json":
		return writeAlertsJSON(os.Stdout, alerts)
	case "table":
		if len(alerts) == 0 {
			fmt.Println(empty)
			return nil
		}
		return writeAlertsTable(os.Stdout, alerts, time.Now())
	default:
		return fmt.Errorf("unknown format %q: use table or json", format)
	}
}

func writeAlertsTable(out io.Writer, alerts []database.AppAlert, now time.Time) error {
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tAPP\tSEVERITY\tSTATUS\tSINCE\tLASTED\tMESSAGE")
	for _, alert := range alerts {
		end := now
		if alert.ResolvedAt != nil {
			end = *alert.ResolvedAt
		}
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", alert.ID, alert.AppName, alert.Severity, alert.State(),
			alert.CreatedAt.Local().Format("2006-01-02 15:04"), formatDuration(end.Sub(alert.CreatedAt)), alert.Message)
	}
	return table.Flush()
}

func writeAlertsJSON(out io.Writer, alerts []database.AppAlert) error {
	type alertJSON struct {
		ID         int64      `json:"id"`
		App        string     `json:"app"`
		Type       string     `json:"type"`
		Severity   string     `json:"severity"`
		Status     string     `json:"status"`
		Message    string     `json:"message"`
		Threshold  float64    `json:"threshold"`
		Value      float64    `json:"value"`
		CreatedAt  time.Time  `json:"created_at"`
		ResolvedAt *time.Time `json:"resolved_at"`
	}
	list := []alertJSON{} // an empty list is [], not null
	for _, a := range alerts {
		list = append(list, alertJSON{a.ID, a.AppName, a.AlertType, a.Severity, a.State(), a.Message,
			a.Threshold, a.CurrentValue, a.CreatedAt, a.ResolvedAt})
	}
	return writeJSON(out, list)
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func formatDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%.0fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%.0fm", d.Minutes())
	case d < 24*time.Hour:
		return fmt.Sprintf("%.1fh", d.Hours())
	default:
		return fmt.Sprintf("%.1fd", d.Hours()/24)
	}
}
