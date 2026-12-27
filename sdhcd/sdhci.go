package sdhcd

// sdhciDivider returns half of the divider for the highest frequency that is not more than the request.
// The divider is 1 or an even number, and 0 selects 1.
func sdhciDivider(clock, frequency uint32) (half uint32, err error) {
	if frequency == 0 {
		return 0, errBus
	}
	if clock <= frequency {
		return 0, nil
	}
	half = uint32((uint64(clock) + 2*uint64(frequency) - 1) / (2 * uint64(frequency)))
	if half > 0x3ff {
		return 0, errBus
	}
	return half, nil
}
