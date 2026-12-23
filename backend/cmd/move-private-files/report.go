package main

import (
	"fmt"
	"io"

	appstoredfiles "github.com/adirkuhn/commerceos/application/storedfiles"
	"github.com/adirkuhn/commerceos/domain/storedfiles"
)

// writeReport prints a run's counts per location, then the totals.
func writeReport(w io.Writer, r *appstoredfiles.Report, opts appstoredfiles.Options) {
	mode := "dry run (nothing copied or changed; -apply to move)"
	if opts.Apply {
		mode = "applied"
	}
	_, _ = fmt.Fprintf(w, "move-private-files: %s\n", mode)
	var total appstoredfiles.Counts
	for _, loc := range storedfiles.Locations {
		c := r.Counts[loc]
		writeCounts(w, string(loc), c, opts)
		total.Found += c.Found
		total.Movable += c.Movable
		total.NotMovable += c.NotMovable
		total.Moved += c.Moved
		total.Failed += c.Failed
		total.Changed += c.Changed
		total.PublicArchived += c.PublicArchived
		total.PublicKept += c.PublicKept
	}
	writeCounts(w, "total", total, opts)
}

func writeCounts(w io.Writer, name string, c appstoredfiles.Counts, opts appstoredfiles.Options) {
	if !opts.Apply {
		_, _ = fmt.Fprintf(w, "%-38s public %d, would move %d, not movable %d\n", name, c.Found, c.Movable, c.NotMovable)
		return
	}
	_, _ = fmt.Fprintf(w, "%-38s public %d, moved %d, not movable %d, failed %d, changed meanwhile %d", name, c.Found, c.Moved, c.NotMovable, c.Failed, c.Changed)
	if opts.ArchivePublic {
		_, _ = fmt.Fprintf(w, ", public copies archived %d, kept (still linked) %d", c.PublicArchived, c.PublicKept)
	}
	_, _ = fmt.Fprintln(w)
}
