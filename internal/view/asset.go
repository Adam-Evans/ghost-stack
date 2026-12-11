// Package view holds the templ components. Pages wrap Layout; fragments are the
// same components rendered alone for htmx swaps and SSE.
package view

import "context"

type assetKey struct{}

// WithAssets stores the asset URL resolver for components rendered under ctx.
func WithAssets(ctx context.Context, url func(string) string) context.Context {
	return context.WithValue(ctx, assetKey{}, url)
}

func asset(ctx context.Context, name string) string {
	if url, ok := ctx.Value(assetKey{}).(func(string) string); ok {
		return url(name)
	}
	return "/assets/" + name
}
