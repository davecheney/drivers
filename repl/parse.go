package repl

// parseUint parses a number that is not above limit. The strconv functions
// add 6 KB to a program, because their errors quote the text.
func parseUint(s string, base, limit uint32) (uint32, error) {
	if s == "" {
		return 0, ErrUsage
	}
	n := uint32(0)
	for i := 0; i < len(s); i++ {
		digit := uint32(s[i]) - '0'
		if c := s[i] | 0x20; c >= 'a' && c <= 'f' {
			digit = uint32(c) - 'a' + 10
		} else if s[i] > '9' {
			return 0, ErrUsage
		}
		if digit >= base || digit > limit || n > (limit-digit)/base {
			return 0, ErrUsage
		}
		n = n*base + digit
	}
	return n, nil
}

// parseBytes parses one hexadecimal byte for each argument.
func parseBytes(args []string) ([]byte, error) {
	data := make([]byte, len(args))
	for i, arg := range args {
		b, err := parseUint(arg, 16, 0xff)
		if err != nil {
			return nil, err
		}
		data[i] = byte(b)
	}
	return data, nil
}
