package cyw43

import (
	"bytes"
	"encoding/binary"
)

// packSettings converts the text to the format of the firmware, brcmf_fw_nvram_strip in Linux.
// Each line ends with a zero, and the last word is the length.
func packSettings(text []byte) []byte {
	var packed []byte
	for len(text) > 0 {
		var line []byte
		line, text, _ = bytes.Cut(text, []byte{'\n'})
		line, _, _ = bytes.Cut(line, []byte{'#'})
		line = bytes.Trim(line, " \t\r")
		if bytes.IndexByte(line, '=') > 0 {
			packed = append(append(packed, line...), 0)
		}
	}
	packed = append(packed, 0)
	for len(packed)%4 != 0 {
		packed = append(packed, 0)
	}
	words := uint32(len(packed) / 4)
	return binary.LittleEndian.AppendUint32(packed, ^words<<16|words)
}
