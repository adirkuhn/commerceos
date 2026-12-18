package ai_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/infrastructure/ai"
)

// #180: a supplier-only ask prompts for the supplier's name and asks for no
// line items, so the model does not run a full extraction.

func TestOpenAIDocumentParser_SupplierOnlyAsksForNoLines(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"output": []map[string]any{{"type": "message",
			"content": []map[string]any{{"type": "output_text", "text": `{"supplier_name":"Example Supplies"}`}}}}})
	}))
	defer server.Close()

	res, err := ai.NewOpenAIDocumentParser("k").WithBaseURL(server.URL).ExtractLineItems(context.Background(),
		procurementDomain.DocumentInput{FileName: "r.pdf", ContentType: "application/pdf", Data: []byte("%PDF"), SupplierOnly: true})

	require.NoError(t, err)
	assert.Equal(t, "Example Supplies", res.SupplierName)
	assert.Empty(t, res.LineItems)
	raw, _ := json.Marshal(body)
	assert.NotContains(t, string(raw), `"line_items"`, "no lines in the schema")
	assert.NotContains(t, string(raw), "Extract every line item", "not the full extraction prompt")
}

func TestAnthropicDocumentParser_SupplierOnlyAsksForNoLines(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": "m",
			"content":     []map[string]any{{"type": "tool_use", "id": "t1", "name": "extract_line_items", "input": map[string]any{"supplier_name": "Example Supplies"}}},
			"stop_reason": "tool_use", "usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
		})
	}))
	defer server.Close()

	res, err := ai.NewAnthropicDocumentParser("k").WithBaseURL(server.URL).ExtractLineItems(context.Background(),
		procurementDomain.DocumentInput{FileName: "r.pdf", ContentType: "application/pdf", Data: []byte("%PDF"), SupplierOnly: true})

	require.NoError(t, err)
	assert.Equal(t, "Example Supplies", res.SupplierName)
	raw, _ := json.Marshal(body["tools"])
	assert.NotContains(t, string(raw), `"line_items"`, "no lines in the tool schema")
	assert.Less(t, body["max_tokens"].(float64), float64(4096), "a short reply is enough")
}

func TestNVIDIADocumentParser_SupplierOnlyAsksForNoLines(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		writeJSON(w, http.StatusOK, chatCompletion(`{"supplier_name":"Example Supplies"}`))
	}))
	defer server.Close()

	res, err := ai.NewNVIDIADocumentParser("k").WithBaseURL(server.URL).ExtractLineItems(context.Background(),
		procurementDomain.DocumentInput{FileName: "r.pdf", ContentType: "application/pdf", ExtractedText: "Example Supplies\nTotal 10,00", SupplierOnly: true})

	require.NoError(t, err)
	assert.Equal(t, "Example Supplies", res.SupplierName)
	raw, _ := json.Marshal(body)
	assert.NotContains(t, string(raw), `"line_items"`)
}

func TestOllamaDocumentParser_SupplierOnlyAsksForNoLines(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		writeNDJSON(w, map[string]any{"model": "m", "created_at": "2026-01-01T00:00:00Z", "done": true,
			"message": map[string]any{"role": "assistant", "content": `{"supplier_name":"Example Supplies"}`}})
	}))
	defer server.Close()

	res, err := ai.NewOllamaDocumentParser(server.URL).ExtractLineItems(context.Background(),
		procurementDomain.DocumentInput{FileName: "r.pdf", ContentType: "application/pdf", ExtractedText: "Example Supplies", SupplierOnly: true})

	require.NoError(t, err)
	assert.Equal(t, "Example Supplies", res.SupplierName)
	raw, _ := json.Marshal(body)
	assert.NotContains(t, string(raw), `"line_items"`)
}
