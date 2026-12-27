package framebuffer

// Mode is the timing of a picture. The horizontal values are in pixels, and the vertical in lines.
type Mode struct {
	Clock uint32 // pixels for each second

	// After the visible part, there is a front porch, a sync pulse and a back porch.
	Width, FrontX, SyncX, BackX  int
	Height, FrontY, SyncY, BackY int

	SyncLow bool // both sync pulses are active low
}

// CEA-861 modes 1 and 4.
var (
	Mode640x480  = Mode{25_175_000, 640, 16, 96, 48, 480, 10, 2, 33, true}
	Mode1280x720 = Mode{74_250_000, 1280, 110, 40, 220, 720, 5, 5, 20, false}
)
