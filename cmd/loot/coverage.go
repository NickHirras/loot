package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/nickhirras/loot/internal/store"
)

func printBasis(w io.Writer, rows []store.MoneyBasis) error {
	if len(rows) == 0 {
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "APP\tSOURCE\tBASIS\tSTATUS\tAMOUNT\tFIRST\tLAST\tMISSING FX")
	hasGross := false
	for _, row := range rows {
		hasGross = hasGross || row.Basis == "customer_gross"
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\n",
			row.Product, row.Source, row.Basis, row.Status, money(row.Amount, row.Currency), row.From, row.To, row.MissingFX)
	}
	if hasGross {
		fmt.Fprintln(tw, "Estimated customer charges are excluded from proceeds. Monthly Play earnings may still be pending.")
	}
	return tw.Flush()
}

func printCoverage(w io.Writer, c store.Coverage) error {
	if err := printBasis(w, c.Money); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "APP\tSOURCE\tREPORT\tSTATUS\tFIRST\tLAST\tROWS\tSUPPRESSED\tCHECKED\tDELAY\tNEXT ACTION")
	for _, item := range c.Reports {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%d\t%s\t%s\t%s\n",
			item.Product, item.Source, item.Report, item.Status, item.First, item.Last, item.Rows, item.Suppressed, item.Checked, item.Delay, item.Next)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if len(c.Observations) > 0 {
		fmt.Fprintln(tw, "\nDAY\tAPP\tSOURCE\tREPORT\tMETRIC\tSTATUS\tVALUE\tDIMENSIONS\tNOTE")
	}
	for _, row := range c.Observations {
		value := "—"
		switch row.Status {
		case "reported", "measured", "estimated", "provisional":
			value = strings.TrimSpace(strconv.FormatFloat(row.Value, 'f', -1, 64) + " " + row.Unit + " " + row.Currency)
		}
		var dimensions []byte
		if len(row.Dimensions) > 0 {
			dimensions, _ = json.Marshal(row.Dimensions)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			row.Day, row.Product, row.Source, row.Report, row.Metric, row.Status, value, dimensions, row.Note)
	}
	if c.More {
		fmt.Fprintf(tw, "\nMore observations available. Increase --offset by %d for the next page.\n", len(c.Observations))
	}
	return tw.Flush()
}
