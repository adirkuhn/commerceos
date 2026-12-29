package ai_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/assistant"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/infrastructure/ai"
	"github.com/adirkuhn/commerceos/internal/netguard"
)

// A tenant's AI connection sets the base URL: one on an internal address
// (the cloud metadata address, a Docker service) reaches nothing, for
// every kind of provider client.
func TestOutbound_aBaseURLOnAnInternalAddressIsRefused(t *testing.T) {
	const metadata = "http://169.254.169.254"
	doc := procurementDomain.DocumentInput{ExtractedText: "1x apple"}
	turn := assistant.ChatTurn{}
	ctx := context.Background()

	calls := map[string]func() error{
		"ollama document": func() error {
			_, err := ai.NewOllamaDocumentParser(metadata).ExtractLineItems(ctx, doc)
			return err
		},
		"ollama chat": func() error {
			_, err := ai.NewOllamaChatModel(metadata).Next(ctx, turn)
			return err
		},
		"openai-compatible chat": func() error {
			_, err := ai.NewNVIDIAChatModel("key").WithBaseURL(metadata).Next(ctx, turn)
			return err
		},
		"anthropic chat": func() error {
			_, err := ai.NewAnthropicChatModel("key").WithBaseURL(metadata).Next(ctx, turn)
			return err
		},
		"openai document": func() error {
			_, err := ai.NewOpenAIDocumentParser("key").WithBaseURL(metadata).ExtractLineItems(ctx, doc)
			return err
		},
	}
	for name, call := range calls {
		err := call()
		assert.True(t, errors.Is(err, netguard.ErrBlocked), "%s: %v", name, err)
	}
}
