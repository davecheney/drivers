package gpio

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestOutputOneStore checks that Set on a static pin compiles to one register write.
func TestOutputOneStore(t *testing.T) {
	if _, err := exec.LookPath("tinygo"); err != nil {
		t.Skip("tinygo is not installed")
	}
	// Go does not cache the result if a file in a directory that the test reads changes.
	if _, err := os.ReadDir("."); err != nil {
		t.Fatal(err)
	}
	for _, opt := range []string{"1", "2", "z"} {
		t.Run("opt="+opt, func(t *testing.T) {
			t.Parallel()
			out := filepath.Join(t.TempDir(), "output.ll")
			cmd := exec.Command("tinygo", "build", "-target=pico", "-opt="+opt, "-o", out, "./testdata/output")
			if msg, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, msg)
			}
			ir, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			checkOneStore(t, string(ir), "main.setHigh", "store volatile i32 33554432, ptr inttoptr (i32 -805306348 to ptr)") // GPIO_OUT_SET
			checkOneStore(t, string(ir), "main.setLow", "store volatile i32 131072, ptr inttoptr (i32 -805306344 to ptr)")    // GPIO_OUT_CLR
		})
	}
}

func checkOneStore(t *testing.T, ir, name, store string) {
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
	if len(code) != 2 || !strings.HasPrefix(code[0], store) || !strings.HasPrefix(code[1], "ret void") {
		t.Errorf("%s is not one store:\n%s", name, m[1])
	}
}
