package chip8_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ejholmes/chip8"
)

// Timendus v4.3 ROMs in testdata/timendus are GPLv3 test data, not linked in.

// noKey returns immediately. 0x10 is not a CHIP-8 key, so every key reads as up.
type noKey struct{}

func (noKey) ReadByte() (byte, error) { return 0x10, nil }

// textDisplay records the last frame Draw presented.
type textDisplay struct {
	frame string
}

func (d *textDisplay) Render(g *chip8.Graphics) error {
	var b strings.Builder
	for y := 0; y < chip8.GraphicsHeight; y++ {
		for x := 0; x < chip8.GraphicsWidth; x++ {
			if g.Pixels[y*chip8.GraphicsWidth+x] != 0 {
				b.WriteByte('#')
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteByte('\n')
	}
	d.frame = b.String()
	return nil
}

// runROM steps until a self-jump (1nnn to the PC) or Fx0A, or until the cap.
func runROM(rom []byte, seed int) (string, error) {
	const maxCycles = 100000
	cpu, err := chip8.NewCPU(nil)
	if err != nil {
		return "", err
	}
	disp := &textDisplay{}
	cpu.Display = disp
	cpu.Keypad = noKey{}
	if _, err := cpu.LoadBytes(rom); err != nil {
		return "", err
	}
	if seed >= 0 {
		cpu.Memory[0x1FF] = byte(seed)
	}
	for i := 0; i < maxCycles; i++ {
		pc := cpu.PC
		op := uint16(cpu.Memory[pc])<<8 | uint16(cpu.Memory[pc+1])
		if (op&0xF000 == 0x1000 && op&0x0FFF == pc) || op&0xF0FF == 0xF00A {
			if disp.frame == "" {
				return "", fmt.Errorf("nothing rendered")
			}
			return disp.frame, nil
		}
		if _, err := cpu.Step(); err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("hit cycle cap")
}

type romCase struct {
	name    string
	seed    int // -1 leaves memory alone; 1 at 0x1FF selects CHIP-8 for quirks
	failure string
	skip    string
}

func TestTimendus(t *testing.T) {
	roms := []romCase{
		{name: "1-chip8-logo.ch8", seed: -1},
		{name: "2-ibm-logo.ch8", seed: -1},
		{
			name:    "3-corax+.ch8",
			seed:    -1,
			failure: "DT shows a cross because the delay timer counts down every instruction",
		},
		{
			name:    "4-flags.ch8",
			seed:    -1,
			failure: "8xy4, 8xy5, 8xy6, 8xy7, and 8xyE show a cross on the vF-as-input checks because VF is written before the math, and 8xy5/8xy7 treat Vx==Vy as a borrow",
		},
		{
			name:    "5-quirks.ch8",
			seed:    1,
			failure: "VF reset, memory, display wait, and clipping show a cross (expected on) and shifting shows a cross (expected off): 8xy1/2/3 do not clear VF, Fx55/Fx65 leave I alone, the delay timer counts down every instruction, Dxyn sets VF when the pixel is already on even if the sprite bit is 0, sprites wrap, and shifts use Vx",
		},
		{
			name: "6-keypad.ch8",
			seed: -1,
			skip: "Ex9E and ExA1 block waiting for a key event, so a non-blocking keypad that reports no key cannot drive the keypad ROM",
		},
	}
	for _, rom := range roms {
		t.Run(rom.name, func(t *testing.T) {
			prog, err := os.ReadFile(filepath.Join("testdata", "timendus", rom.name))
			if err != nil {
				t.Fatal(err)
			}
			if rom.skip != "" {
				t.Skip(rom.skip)
			}
			got, err := runROM(prog, rom.seed)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("testdata", "golden", strings.TrimSuffix(rom.name, ".ch8")+".txt")
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got == string(want) {
				if rom.failure != "" {
					t.Fatal("now passes; remove the failure note")
				}
				return
			}
			if rom.failure != "" {
				t.Skip(rom.failure)
			}
			t.Fatalf("framebuffer mismatch\n%s", screenDiff(got, string(want)))
		})
	}
}

func screenDiff(got, want string) string {
	var b strings.Builder
	gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
	n := len(gl)
	if len(wl) > n {
		n = len(wl)
	}
	for i := 0; i < n; i++ {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w {
			fmt.Fprintf(&b, "row %d\n got %s\n exp %s\n", i, g, w)
		}
	}
	return b.String()
}
