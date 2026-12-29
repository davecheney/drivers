package gpio

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestOutputOneStore checks that Set on a static pin of the chip compiles to one register write.
// On the AVR, the load and the store become one sbi or cbi instruction.
func TestOutputOneStore(t *testing.T) {
	needTinyGo(t)
	for _, test := range []struct {
		target    string
		high, low []string
	}{
		{
			"pico",
			[]string{"store volatile i32 8192, ptr inttoptr (i32 -805306348 to ptr)"},   // GPIO_OUT_SET
			[]string{"store volatile i32 131072, ptr inttoptr (i32 -805306344 to ptr)"}, // GPIO_OUT_CLR
		},
		{
			"pico2",
			[]string{"store volatile i32 8192, ptr inttoptr (i32 -805306344 to ptr)"},   // GPIO_OUT_SET
			[]string{"store volatile i32 131072, ptr inttoptr (i32 -805306336 to ptr)"}, // GPIO_OUT_CLR
		},
		{
			"waveshare-rp2350-pizero",
			[]string{"store volatile i32 2048, ptr inttoptr (i32 -805306340 to ptr)"},  // GPIO_HI_OUT_SET
			[]string{"store volatile i32 32768, ptr inttoptr (i32 -805306332 to ptr)"}, // GPIO_HI_OUT_CLR
		},
		{
			"raspberrypi-3b",
			[]string{"store volatile i32 8192, ptr inttoptr (i32 1059061788 to ptr)"},   // GPSET0
			[]string{"store volatile i32 131072, ptr inttoptr (i32 1059061800 to ptr)"}, // GPCLR0
		},
		{
			"beaglebone-black",
			[]string{"store volatile i32 8192, ptr inttoptr (i32 1208271252 to ptr)"},   // SETDATAOUT
			[]string{"store volatile i32 131072, ptr inttoptr (i32 1208271248 to ptr)"}, // CLEARDATAOUT
		},
		{
			"xiao-esp32c3",
			[]string{"store volatile i32 8192, ptr inttoptr (i32 1610629128 to ptr)"},   // OUT_W1TS
			[]string{"store volatile i32 131072, ptr inttoptr (i32 1610629132 to ptr)"}, // OUT_W1TC
		},
		{
			"arduino",
			[]string{"load volatile i8, ptr inttoptr (i16 40 to ptr)", "or i8 %0, 32", "store volatile i8 %1, ptr inttoptr (i16 40 to ptr)"},  // PORTC
			[]string{"load volatile i8, ptr inttoptr (i16 43 to ptr)", "and i8 %0, -3", "store volatile i8 %1, ptr inttoptr (i16 43 to ptr)"}, // PORTD
		},
	} {
		for _, opt := range []string{"1", "2", "z"} {
			t.Run(test.target+"/opt="+opt, func(t *testing.T) {
				t.Parallel()
				ir := string(build(t, "output.ll", "-target="+test.target, "-opt="+opt, "./testdata/output"))
				checkCode(t, ir, "main.setHigh", test.high)
				checkCode(t, ir, "main.setLow", test.low)
			})
		}
	}
}

// TestPinWritesNoRegisters checks that the definition of pins does not change the binary.
func TestPinWritesNoRegisters(t *testing.T) {
	needTinyGo(t)
	for _, test := range []struct{ target, format string }{
		{"pico", ".hex"},
		{"pico2", ".hex"},
		{"waveshare-rp2350-pizero", ".hex"},
		{"raspberrypi-3b", ".bin"},
		{"beaglebone-black", ".bin"},
		{"xiao-esp32c3", ".bin"},
		{"arduino", ".hex"},
	} {
		t.Run(test.target, func(t *testing.T) {
			t.Parallel()
			without := build(t, "without"+test.format, "-target="+test.target, "./testdata/inert")
			with := build(t, "with"+test.format, "-target="+test.target, "-tags=pins", "./testdata/inert")
			if !bytes.Equal(with, without) {
				t.Error("the definition of two pins changes the binary")
			}
		})
	}
}

func needTinyGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("tinygo"); err != nil {
		t.Skip("tinygo is not installed")
	}
	// Go does not cache the result if a file in a directory that the test reads changes.
	if _, err := os.ReadDir("."); err != nil {
		t.Fatal(err)
	}
}

func build(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	if msg, err := exec.Command("tinygo", append([]string{"build", "-o", out}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, msg)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func checkCode(t *testing.T, ir, name string, want []string) {
	t.Helper()
	m := regexp.MustCompile(`(?ms)^define [^\n]*@` + regexp.QuoteMeta(name) + `\([^\n]*\n(.*?)^}`).FindStringSubmatch(ir)
	if m == nil {
		t.Errorf("%s is not in the output", name)
		return
	}
	var code []string
	for _, line := range strings.Split(m[1], "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasSuffix(line, ":") && !strings.HasPrefix(line, ";") && !strings.HasPrefix(line, "#dbg") {
			code = append(code, line)
		}
	}
	want = append(want, "ret void")
	ok := len(code) == len(want)
	for i := 0; ok && i < len(want); i++ {
		ok = strings.Contains(code[i], want[i])
	}
	if !ok {
		t.Errorf("%s is not one register write:\n%s", name, m[1])
	}
}
