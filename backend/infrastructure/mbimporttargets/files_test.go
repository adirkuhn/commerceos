package mbimporttargets_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/infrastructure/mbimporttargets"
)

func TestFileRefused_checksLikeAnUpload(t *testing.T) {
	var tg *mbimporttargets.Targets
	kind, err := tg.FileRefused([]byte("%PDF-1.4\n%%EOF"))
	assert.NoError(t, err)
	assert.Equal(t, "application/pdf", kind)

	kind, err = tg.FileRefused([]byte("GIF89a\x01\x00\x01\x00"))
	assert.ErrorIs(t, err, incoming.ErrFileType)
	assert.Equal(t, "image/gif", kind, "the kind is named in the problem")
}
