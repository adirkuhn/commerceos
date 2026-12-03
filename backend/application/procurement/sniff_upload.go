package procurement

import (
	"net/http"
	"strings"
	"unicode/utf8"

	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
)

// MaxDocumentBytes bounds an uploaded purchase order document or supplier
// invoice.
const MaxDocumentBytes = 10 << 20

// SniffDocument reads what an uploaded document really is from its bytes,
// not from what the browser said: a PDF, an XLSX workbook (a zip named
// .xlsx) or a CSV (UTF-8 text named .csv). Anything else is refused.
func SniffDocument(fileName string, data []byte) (string, error) {
	name := strings.ToLower(fileName)
	switch ct := http.DetectContentType(data); {
	case len(data) == 0:
		return "", procurementDomain.ErrUnsupportedFileType
	case ct == "application/pdf":
		return "application/pdf", nil
	case ct == "application/zip" && strings.HasSuffix(name, ".xlsx"):
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", nil
	case strings.HasPrefix(ct, "text/plain") && strings.HasSuffix(name, ".csv") && utf8.Valid(data):
		return "text/csv", nil
	}
	return "", procurementDomain.ErrUnsupportedFileType
}
