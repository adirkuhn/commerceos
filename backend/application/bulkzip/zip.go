// Package bulkzip gathers the files of a bulk selection (each document's
// PDF) into one zip file.
package bulkzip

import (
	"archive/zip"
	"bytes"
	"fmt"
	"path"
	"strings"

	"github.com/adirkuhn/commerceos/domain/bulk"
)

// File is one document's file.
type File struct {
	Name string
	Data []byte
}

// Zip puts each selected document's file in one zip, named as it would be
// on its own (a repeated name gets a counter). Documents whose file could
// not be made are reported and left out; when none could, data is nil.
func Zip(ids []string, file func(id string) (*File, error)) (data []byte, outcomes []bulk.Outcome, err error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := map[string]int{}
	added := 0
	outcomes, err = bulk.Each(ids, func(id string) error {
		f, err := file(id)
		if err != nil {
			return err
		}
		w, err := zw.Create(uniqueName(names, f.Name))
		if err != nil {
			return err
		}
		if _, err := w.Write(f.Data); err != nil {
			return err
		}
		added++
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, nil, fmt.Errorf("bulkzip: %w", err)
	}
	if added == 0 {
		return nil, outcomes, nil
	}
	return buf.Bytes(), outcomes, nil
}

// uniqueName is name, or name with a counter before its extension when
// already used.
func uniqueName(used map[string]int, name string) string {
	used[name]++
	n := used[name]
	if n == 1 {
		return name
	}
	ext := path.Ext(name)
	return fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n, ext)
}
