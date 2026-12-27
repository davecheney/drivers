// This example prints the ID of the Wi-Fi chip on the Raspberry Pi Zero W and 3B, which is an SDIO device.
// It starts from U-Boot.
package main

import (
	"time"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/sdhcd"
)

func main() {
	power.Set(false)
	time.Sleep(10 * time.Millisecond)
	power.Set(true)

	device, err := sdhcd.Open(sdhcd.NewSDHCI())
	if err != nil {
		println(err.Error())
		return
	}
	println(hex4(device.Vendor)+":"+hex4(device.Product)+", functions:", device.Functions)
}

func hex4(v uint16) string {
	s := string(ascii.AppendHex(nil, v, false))
	return "0000"[len(s):] + s
}
