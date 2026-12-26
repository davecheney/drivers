//go:build bcm2711

package bcmfb

import "device/arm64"

func cleanDCache(addr, size uintptr) { arm64.CleanDCache(addr, size) }
