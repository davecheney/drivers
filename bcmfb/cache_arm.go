//go:build bcm2711 || bcm2835 || bcm2836 || bcm2837

package bcmfb

import "device/arm"

func cleanDCache(addr, size uintptr) { arm.CleanDCache(addr, size) }
