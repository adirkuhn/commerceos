package bulkzip_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/bulkzip"
	"github.com/adirkuhn/commerceos/domain/bulk"
)

func TestZip_EachFileOnceWithRepeatedNamesCounted(t *testing.T) {
	data, outcomes, err := bulkzip.Zip([]string{"a", "b", "c", "d"}, func(id string) (*bulkzip.File, error) {
		if id == "c" {
			return nil, errors.New("cannot draw")
		}
		name := "quote-" + id + ".pdf"
		if id == "d" {
			name = "quote-a.pdf"
		}
		return &bulkzip.File{Name: name, Data: []byte("%PDF " + id)}, nil
	})

	require.NoError(t, err)
	require.Len(t, outcomes, 4)
	assert.False(t, outcomes[2].OK())
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"quote-a.pdf", "quote-b.pdf", "quote-a (2).pdf"}, names)
}

func TestZip_NeverTheSameEntryName(t *testing.T) {
	given := map[string]string{"1": "Acme BV - concept.pdf", "2": "Acme BV - concept (2).pdf", "3": "Acme BV - concept.pdf", "4": "ACME BV - CONCEPT.PDF"}
	data, _, err := bulkzip.Zip([]string{"1", "2", "3", "4"}, func(id string) (*bulkzip.File, error) {
		return &bulkzip.File{Name: given[id], Data: []byte(id)}, nil
	})
	require.NoError(t, err)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	// Unique also where case does not count (Windows, macOS).
	assert.Equal(t, []string{"Acme BV - concept.pdf", "Acme BV - concept (2).pdf", "Acme BV - concept (3).pdf", "ACME BV - CONCEPT (4).PDF"}, names)
}

func TestZip_NoneMadeIsNoFile(t *testing.T) {
	data, outcomes, err := bulkzip.Zip([]string{"a"}, func(string) (*bulkzip.File, error) { return nil, errors.New("x") })
	require.NoError(t, err)
	assert.Nil(t, data)
	assert.Len(t, outcomes, 1)

	_, _, err = bulkzip.Zip(nil, nil)
	assert.ErrorIs(t, err, bulk.ErrEmpty)
}
