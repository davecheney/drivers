//go:build bcm2711 || bcm2835 || bcm2836 || bcm2837

package eth

import (
	"device/bcm"
	"errors"
)

var errNoMAC = errors.New("eth: firmware has no MAC address")

// VideoCoreMAC returns the MAC address of a Raspberry Pi. The firmware has it.
func VideoCoreMAC() (mac [6]byte, err error) {
	// arch/arm/mach-bcm283x/include/mach/mbox.h in U-Boot
	const getMACAddress = 0x00010003
	message := [8]uint32{2: getMACAddress, 3: 8}
	if err := bcm.Mailbox0.Property(message[:]); err != nil {
		return mac, err
	}
	for i := range mac {
		mac[i] = byte(message[5+i/4] >> (i % 4 * 8))
	}
	if mac == [6]byte{} {
		return mac, errNoMAC
	}
	return mac, nil
}
