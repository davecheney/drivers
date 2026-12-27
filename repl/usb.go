package repl

import (
	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/usbhost"
)

// USB returns the usb command, which prints the devices on a bus. Each line has the
// address, the vendor and product in hexadecimal, the speed and the class of each interface.
func USB(hosts ...*usbhost.Host) Command {
	return indexed("usb", "tree", hosts,
		func(h *usbhost.Host) string { return ascii.Itoa(len(h.Devices())) + " devices" },
		func(out Port, h *usbhost.Host, args []string) error {
			if len(args) != 1 || args[0] != "tree" {
				return ErrUsage
			}
			for _, d := range h.Devices() {
				line := ""
				for p := d.Parent; p != nil; p = p.Parent {
					line += "  "
				}
				line += ascii.Itoa(int(d.Address)) + ": " + hex4(d.Vendor) + ":" + hex4(d.Product) + " " + d.Speed.String() + ", class"
				for _, i := range d.Interfaces {
					line += " " + ascii.Itoa(int(i.Class))
				}
				out.Write([]byte(line + "\r\n"))
			}
			return nil
		})
}

func hex4(v uint16) string {
	s := string(ascii.AppendHex(nil, v, false))
	return "0000"[len(s):] + s
}
