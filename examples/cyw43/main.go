// This example starts the firmware of the Wi-Fi chip on the Raspberry Pi Zero W and 3B.
// It starts from U-Boot. NDM.md has the commands that download firmware.bin and settings.txt.
package main

import (
	_ "embed"
	"time"

	"tinygo.org/x/drivers/cyw43"
	"tinygo.org/x/drivers/sdhcd"
)

//go:embed firmware.bin
var firmware []byte

//go:embed settings.txt
var settings []byte

func main() {
	wifi := &cyw43.Device{
		Controller: sdhcd.NewSDHCI(),
		Power:      power,
		Firmware:   firmware,
		Settings:   settings,
	}
	start := time.Now()
	if err := wifi.Start(); err != nil {
		println(err.Error())
		return
	}
	println("the Wi-Fi firmware started in", time.Since(start).Milliseconds(), "ms")
}
