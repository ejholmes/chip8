package chip8

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Timendus v4.3 ROMs in testdata/timendus are GPLv3 test data, not linked in.

// -update rewrites a golden only after it matches, or if the file is missing.
var update = flag.Bool("update", false, "rewrite golden screens that already match")

// noKey returns immediately. 0x10 is not a CHIP-8 key, so every key reads as up.
type noKey struct{}

func (noKey) ReadByte() (byte, error) { return 0x10, nil }

// runROM steps until a self-jump (1nnn to the PC) or Fx0A, or until the cap.
func runROM(rom []byte, seed int) (string, error) {
	const maxCycles = 100000
	cpu, err := NewCPU(nil)
	if err != nil {
		return "", err
	}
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
		if op&0xF000 == 0x1000 && op&0x0FFF == pc || op&0xF0FF == 0xF00A {
			return framebuffer(&cpu.Graphics), nil
		}
		if _, err := cpu.Step(); err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("hit cycle cap")
}

func framebuffer(g *Graphics) string {
	var b strings.Builder
	for y := 0; y < GraphicsHeight; y++ {
		for x := 0; x < GraphicsWidth; x++ {
			if g.Pixels[y*GraphicsWidth+x] != 0 {
				b.WriteByte('#')
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

type romCase struct {
	name    string
	sum     string
	seed    int // -1 leaves memory alone; 1 at 0x1FF selects CHIP-8 for quirks
	failure string
	skip    string
}

func TestTimendus(t *testing.T) {
	roms := []romCase{
		{name: "1-chip8-logo.ch8", sum: "37826618d9053d934cc623eeb005d0d73b66f2c619ebef6e25ed3ac62de8140a", seed: -1},
		{name: "2-ibm-logo.ch8", sum: "053cf3da488369c2b5943abacced3b9c34a48db192ffefeea4cc0bd51e96c4bf", seed: -1},
		{
			name:    "3-corax+.ch8",
			sum:     "e6f5cf81effc785f9e1dc85f398094269b2f85ad6abeee0b3c32fb4503086482",
			seed:    -1,
			failure: "DT shows a cross because the delay timer counts down every instruction",
		},
		{
			name:    "4-flags.ch8",
			sum:     "f7a020d703434f7bbc56bf39854d9e344b0de48cbda5b221a487c5b4479b7c5f",
			seed:    -1,
			failure: "8xy4, 8xy5, 8xy6, 8xy7, and 8xyE show a cross on the vF-as-input checks because VF is written before the math, and 8xy5/8xy7 treat Vx==Vy as a borrow",
		},
		{
			name:    "5-quirks.ch8",
			sum:     "a22054cc7f304a36bc7513ca744ca109ba040b2886378df8c9f06c9792065e98",
			seed:    1,
			failure: "VF reset, memory, display wait, and clipping show a cross (expected on) and shifting shows a cross (expected off): 8xy1/2/3 do not clear VF, Fx55/Fx65 leave I alone, the delay timer counts down every instruction, Dxyn sets VF when the pixel is already on even if the sprite bit is 0, sprites wrap, and shifts use Vx",
		},
		{
			name: "6-keypad.ch8",
			sum:  "1a5c9be7ac738cfbd25a5c38ff8fe21be7b1d1762c86884dbe50eba83ab29617",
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
			if sha256hex(prog) != rom.sum {
				t.Fatalf("checksum mismatch for %s", rom.name)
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
			missing := os.IsNotExist(err)
			if err != nil && !missing {
				t.Fatal(err)
			}
			match := !missing && got == string(want)
			if *update && rom.failure == "" && (match || missing) {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if match || (missing && *update && rom.failure == "") {
				return
			}
			if rom.failure != "" {
				t.Skip(rom.failure)
			}
			t.Fatalf("framebuffer mismatch\n%s", screenDiff(got, string(want)))
		})
	}
}

func sha256hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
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
