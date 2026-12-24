package main

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	appstoredfiles "github.com/adirkuhn/commerceos/application/storedfiles"
	"github.com/adirkuhn/commerceos/domain/storedfiles"
)

func TestWriteReport(t *testing.T) {
	r := &appstoredfiles.Report{Counts: map[storedfiles.Location]appstoredfiles.Counts{
		storedfiles.PurchaseOrderDocument: {Found: 3, Movable: 2, NotMovable: 1, Moved: 2, PublicArchived: 2},
		storedfiles.DiscardPhoto:          {Found: 1, Movable: 1, Moved: 1, PublicKept: 1},
	}}

	var dry bytes.Buffer
	writeReport(&dry, r, appstoredfiles.Options{})
	assert.Contains(t, dry.String(), "dry run")
	assert.Contains(t, dry.String(), "public 3, would move 2, not movable 1")
	assert.Regexp(t, `total\s+public 4, would move 3, not movable 1`, dry.String())

	var applied bytes.Buffer
	writeReport(&applied, r, appstoredfiles.Options{Apply: true, ArchivePublic: true})
	assert.Regexp(t, `total\s+public 4, moved 3, not movable 1, failed 0, changed meanwhile 0, public copies archived 2, kept \(still linked\) 1`, applied.String())
}
