package providers

import "context"

// ExistingOpenAIProviders returns the list of existing OpenAI providers.
// It takes a context.Context as an argument to allow for cancellation of the operation.
func ExistingOpenAIProviders(ctx context.Context) ([]Provider, error) {
	// STUB: In a real implementation, this function would read the configuration for OpenAI providers
	// from the appropriate source and return the list of existing providers.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []Provider{}, nil
}
