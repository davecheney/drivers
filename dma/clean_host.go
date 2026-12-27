//go:build !tinygo

package dma

// Clean does nothing in host tests.
func Clean[T any](p []T) {}
