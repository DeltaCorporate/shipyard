package cmd

import (
	"fmt"
	"io"
	"log"
	"os"
	"text/tabwriter"
	"time"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/manifests"
	"github.com/spf13/cobra"
)

const eventsInterval = 3 * time.Second

var eventsCmd = &cobra.Command{
	Use:   "events [app-name]",
	Short: "Show the Kubernetes events of your applications",
	Long: `Show what Kubernetes reports about your applications: pods that start or crash,
images that cannot be pulled, failed health checks, scaling.

Kubernetes forgets events after a while, usually one hour.

Examples:
  shipyard events                     # Events of every app
  shipyard events my-app              # Events of one app
  shipyard events my-app --follow     # Keep showing new events
  shipyard events --type warning      # Only problems`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		follow, _ := cmd.Flags().GetBool("follow")
		since, _ := cmd.Flags().GetDuration("since")
		eventType, _ := cmd.Flags().GetString("type")
		format, _ := cmd.Flags().GetString("format")
		if err := runEvents(firstArg(args), follow, since, eventType, format); err != nil {
			log.Fatalf("Events command failed: %v", err)
		}
	},
}

func init() {
	eventsCmd.Flags().BoolP("follow", "f", false, "Keep showing new events")
	eventsCmd.Flags().DurationP("since", "s", time.Hour, "Show events since this duration")
	eventsCmd.Flags().StringP("type", "t", "", "Only show this type (normal, warning)")
	eventsCmd.Flags().String("format", "table", "Output format (table, json)")
}

func runEvents(appName string, follow bool, since time.Duration, eventType, format string) error {
	if eventType != "" && eventType != "normal" && eventType != "warning" {
		return fmt.Errorf("unknown type %q: Kubernetes events are normal or warning, and problems are warnings", eventType)
	}
	if format != "table" && format != "json" {
		return fmt.Errorf("unknown format %q: use table or json", format)
	}
	if follow && format == "json" {
		return fmt.Errorf("--follow only works with the table format")
	}

	client, err := k8s.NewClient()
	if err != nil {
		return err
	}
	name := ""
	if appName == "" {
		client = client.InNamespace(os.Getenv("SHIPYARD_NAMESPACE")) // every namespace when empty
	} else {
		db, err := database.NewDB()
		if err != nil {
			return err
		}
		client, name, err = manifests.LocateApp(client, db, appName)
		db.Close()
		if err != nil {
			return err
		}
	}

	start := time.Now().Add(-since)
	read := func() ([]k8s.AppEvent, error) {
		events, err := client.AppEvents(name)
		return selectEvents(events, eventType, start), err
	}
	events, err := read()
	if err != nil {
		return err
	}
	if !follow {
		if format == "json" {
			return writeJSON(os.Stdout, events)
		}
		if len(events) == 0 {
			fmt.Printf("No events in the last %v. Kubernetes forgets them after a while, usually one hour.\n", since)
			return nil
		}
		return writeEventsTable(os.Stdout, events)
	}

	fmt.Fprintln(os.Stderr, "Showing new events, press Ctrl+C to stop")
	seen := printNewEvents(os.Stdout, events, nil)
	for {
		time.Sleep(eventsInterval)
		events, err := read()
		if err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  %v\n", err)
			continue
		}
		seen = printNewEvents(os.Stdout, events, seen)
	}
}

func selectEvents(events []k8s.AppEvent, eventType string, since time.Time) []k8s.AppEvent {
	selected := []k8s.AppEvent{} // an empty list is [] in JSON, not null
	for _, event := range events {
		if !event.Time.Before(since) && (eventType == "" || event.Type == eventType) {
			selected = append(selected, event)
		}
	}
	return selected
}

// printNewEvents writes the events that were not seen yet, and returns the ones to skip next time.
func printNewEvents(out io.Writer, events []k8s.AppEvent, seen map[string]bool) map[string]bool {
	now := map[string]bool{}
	for _, event := range events {
		now[event.ID] = true
		if !seen[event.ID] {
			fmt.Fprintf(out, "%s  %-7s  %s  %s%s: %s\n", event.Time.Local().Format("15:04:05"), event.Type,
				event.Object, event.Reason, times(event), event.Message)
		}
	}
	return now
}

func writeEventsTable(out io.Writer, events []k8s.AppEvent) error {
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "TIME\tTYPE\tAPP\tOBJECT\tREASON\tMESSAGE")
	for _, event := range events {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s%s\t%s\n", event.Time.Local().Format("Jan 02 15:04:05"), event.Type,
			event.App, event.Kind+"/"+event.Object, event.Reason, times(event), event.Message)
	}
	return table.Flush()
}

func times(event k8s.AppEvent) string {
	if event.Count > 1 {
		return fmt.Sprintf(" (x%d)", event.Count)
	}
	return ""
}
