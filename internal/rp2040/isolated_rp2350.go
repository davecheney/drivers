//go:build rp2350

package rp2040

import "device/rp"

// isolated disconnects a pad from its function after a reset, RP2350 datasheet 9.7.
const isolated = rp.PADS_BANK0_GPIO0_ISO
