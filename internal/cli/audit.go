package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/flarebyte/gh-corkboard/internal/auditui"
	"github.com/flarebyte/gh-corkboard/internal/board"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"
)

func auditCommand(jsonOutput *bool, asFlag *pflag.Flag) *cobra.Command {
	group := &cobra.Command{Use: "audit", Short: "Inspect document change history"}
	var format string
	log := &cobra.Command{
		Use:     "log",
		Short:   "Show document changes in the current Git worktree",
		Long:    "Read the worktree-wide document history using board-file permissions. No registered principal is required.",
		Example: "  gh corkboard audit log\n  gh corkboard audit log --format csv",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if format != "table" && format != "csv" {
				return fmt.Errorf("audit log --format must be table or csv")
			}
			if *jsonOutput {
				return fmt.Errorf("audit log supports table or csv via --format")
			}
			log, err := board.ReadAuditLog("")
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if format == "csv" {
				_, err := out.Write(log.CSV)
				return err
			}
			return writeAuditTable(out, log)
		},
	}
	log.Flags().StringVar(&format, "format", "table", "Output format (table or csv)")
	group.AddCommand(log)
	group.AddCommand(&cobra.Command{
		Use: "ui", Short: "Open the live audit dashboard", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if asFlag.Changed {
				return fmt.Errorf("audit ui runs as the board administrator and does not accept --as")
			}
			if *jsonOutput {
				return fmt.Errorf("audit ui does not support --json")
			}
			if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
				return fmt.Errorf("audit ui requires an interactive terminal; use audit log for noninteractive output")
			}
			initial, err := board.ReadAuditDashboardSnapshot("")
			if err != nil {
				return err
			}
			return auditui.Run(os.Stdin, os.Stdout, initial, func() (board.AuditDashboardSnapshot, error) {
				return board.ReadAuditDashboardSnapshot("")
			}, func(id string) (board.DocumentPreview, error) {
				var preview board.DocumentPreview
				err := board.WithDocuments("", initial.Administrator, false, func(d *board.Documents) error {
					var err error
					preview, err = d.Preview(id, board.DocumentPreviewLimit)
					return err
				})
				return preview, err
			})
		},
	})
	return group
}

func writeAuditTable(out io.Writer, log board.AuditLog) error {
	slices.SortStableFunc(log.Entries, board.CompareAuditTimestamps)
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, strings.Join(slices.Delete(slices.Clone(log.Header), 9, 10), "\t")); err != nil {
		return err
	}
	for _, entry := range log.Entries {
		cells := slices.Clone(entry.Cells)
		if cells[9] != "" {
			cells[8] = cells[9] + " → " + cells[8]
		}
		if cells[11] == "" {
			cells[11] = "-"
		}
		for i, cell := range cells {
			cells[i] = escapeAuditCell(cell)
		}
		if _, err := fmt.Fprintln(table, strings.Join(slices.Delete(cells, 9, 10), "\t")); err != nil {
			return err
		}
	}
	return table.Flush()
}

func escapeAuditCell(cell string) string {
	var escaped strings.Builder
	for _, r := range cell {
		switch {
		case r == '\\':
			escaped.WriteString(`\\`)
		case unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control) || r == '\u2028' || r == '\u2029':
			quoted := strconv.QuoteRune(r)
			escaped.WriteString(quoted[1 : len(quoted)-1])
		default:
			escaped.WriteRune(r)
		}
	}
	return escaped.String()
}
