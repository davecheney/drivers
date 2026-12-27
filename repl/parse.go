package repl

import "tinygo.org/x/drivers/internal/ascii"

// parseUint parses a decimal number that is not above limit.
func parseUint(s string, limit uint) (uint, error) {
	n, ok := ascii.ParseUint(s)
	if !ok || n > limit {
		return 0, ErrUsage
	}
	return n, nil
}

// parseBytes parses one hexadecimal byte for each argument.
func parseBytes(args []string) ([]byte, error) {
	data := make([]byte, len(args))
	for i, arg := range args {
		b, ok := ascii.ParseHex[uint8](arg)
		if !ok {
			return nil, ErrUsage
		}
		data[i] = b
	}
	return data, nil
}
