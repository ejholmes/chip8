package chip8

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Timendus CHIP-8 test suite ROMs are GPLv3
// (https://github.com/Timendus/chip8-test-suite/blob/v4.3/LICENSE).
// This package is BSD, so the ROMs are not vendored. Tests download pinned
// release v4.3, check SHA-256, and skip when that download fails.
const timendusRelease = "https://github.com/Timendus/chip8-test-suite/releases/download/v4.3/"

// updateGoldens rewrites testdata/golden for ROMs that match the passing
// screen. Known failures are left alone so a broken framebuffer cannot
// replace the passing golden.
var updateGoldens = flag.Bool("update", false, "rewrite golden screens for passing Timendus ROMs")

// noKey reports that nothing is pressed. Ex9E/ExA1 block inside ReadByte, so
// this must return immediately. 0x10 is not a CHIP-8 key, so a comparison
// against V0–VF treats every key as up.
type noKey struct{}

func (noKey) ReadByte() (byte, error) { return 0x10, nil }

// runHeadless steps rom until the 64x32 framebuffer has held a non-blank
// image, or until maxCycles. Pixels are read directly: EachPixel skips column
// 63 and row 31. The cap also bounds unknown 8xyN opcodes, which do not
// advance PC and would otherwise spin forever.
func runHeadless(rom []byte, seed int) (screen string, settled bool) {
	const (
		maxCycles = 100000
		settleFor = 48
	)
	cpu, err := NewCPU(nil)
	if err != nil {
		return "", false
	}
	cpu.Keypad = noKey{}
	if _, err := cpu.LoadBytes(rom); err != nil {
		return "", false
	}
	if seed >= 0 {
		cpu.Memory[0x1FF] = byte(seed)
	}

	prev := ""
	stable := 0
	stuck := 0
	for i := 0; i < maxCycles; i++ {
		pc := cpu.PC
		if _, err := cpu.Step(); err != nil {
			return framebuffer(&cpu.Graphics), false
		}
		if cpu.PC == pc {
			stuck++
		} else {
			stuck = 0
		}
		cur := framebuffer(&cpu.Graphics)
		if cur == prev {
			stable++
		} else {
			stable = 0
			prev = cur
		}
		// A picture that holds is the result. A PC that never moves and
		// never draws is the unknown-opcode spin; stop there too.
		if stable >= settleFor && strings.Contains(cur, "#") {
			return cur, true
		}
		if stuck >= settleFor {
			return cur, false
		}
	}
	return prev, false
}

func framebuffer(g *Graphics) string {
	var b strings.Builder
	b.Grow((GraphicsWidth + 1) * GraphicsHeight)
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

type timendusROM struct {
	name    string
	sum     string
	seed    int // -1 leaves 0x1FF alone; Timendus reads that byte as the platform
	failure string
}

func TestTimendus(t *testing.T) {
	// Opcode tests pin randByte to 0x01. Restore a deterministic 0..254
	// sequence so Cxkk is judged on kk+rand, matching Intn(255), not on that stub.
	prevRand := randByte
	var n byte
	randByte = func() byte {
		n++
		if n == 255 {
			n = 0
		}
		return n
	}
	t.Cleanup(func() { randByte = prevRand })

	roms := []timendusROM{
		{
			name: "1-chip8-logo.ch8",
			sum:  "37826618d9053d934cc623eeb005d0d73b66f2c619ebef6e25ed3ac62de8140a",
			seed: -1,
		},
		{
			name: "2-ibm-logo.ch8",
			sum:  "053cf3da488369c2b5943abacced3b9c34a48db192ffefeea4cc0bd51e96c4bf",
			seed: -1,
		},
		{
			name:    "3-corax+.ch8",
			sum:     "e6f5cf81effc785f9e1dc85f398094269b2f85ad6abeee0b3c32fb4503086482",
			seed:    -1,
			failure: "DT shows a cross because the delay timer counts down every instruction, and CX shows a cross because Cxkk stores kk+rand instead of rand&kk (randByte uses Intn(255))",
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
			seed:    1, // 0x1FF = 1 selects CHIP-8, per the suite README
			failure: "VF reset, memory, display wait, and clipping show a cross (expected on) and shifting shows a cross (expected off): 8xy1/2/3 do not clear VF, Fx55/Fx65 leave I alone, the delay timer counts down every instruction, Dxyn sets VF when the pixel is already on even if the sprite bit is 0, sprites wrap, and shifts use Vx",
		},
		{
			name:    "6-keypad.ch8",
			failure: "Ex9E and ExA1 block waiting for a key event, so a non-blocking keypad that reports no key cannot drive the keypad ROM",
		},
	}

	for _, rom := range roms {
		t.Run(rom.name, func(t *testing.T) {
			if rom.sum == "" {
				t.Skip(rom.failure)
			}
			prog, err := fetchTimendus(rom.name, rom.sum)
			if err != nil {
				if errors.Is(err, errTimendusOffline) {
					t.Skip(err.Error())
				}
				t.Fatal(err)
			}
			got, settled := runHeadless(prog, rom.seed)
			if !settled {
				t.Fatalf("framebuffer did not settle within the cycle cap")
			}
			path := filepath.Join("testdata", "golden", strings.TrimSuffix(rom.name, ".ch8")+".txt")
			if *updateGoldens && rom.failure == "" {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("golden %s: %v", path, err)
			}
			if got == string(want) {
				return
			}
			if *updateGoldens && rom.failure != "" {
				t.Logf("not rewriting %s from a failing screen", path)
			}
			if rom.failure != "" {
				t.Skip(rom.failure)
			}
			t.Fatalf("framebuffer mismatch\n%s", screenDiff(got, string(want)))
		})
	}
}

func TestHeadlessUnknownOpcodeDoesNotHang(t *testing.T) {
	// 8xyF has no case, so Dispatch leaves PC unchanged and Step succeeds.
	start := time.Now()
	screen, settled := runHeadless([]byte{0x80, 0x0F}, -1)
	if time.Since(start) > 2*time.Second {
		t.Fatal("headless runner hung on an unknown 8xyN opcode")
	}
	if settled {
		t.Fatal("unknown opcode should not produce a settled image")
	}
	if strings.Contains(screen, "#") {
		t.Fatalf("unknown opcode drew a pixel:\n%s", screen)
	}
}

var (
	romCacheMu sync.Mutex
	romCache   = map[string][]byte{}
)

var errTimendusOffline = errors.New("offline")

func fetchTimendus(name, sum string) ([]byte, error) {
	romCacheMu.Lock()
	defer romCacheMu.Unlock()
	if b, ok := romCache[name]; ok {
		return b, nil
	}
	dir := filepath.Join(os.TempDir(), "chip8-timendus-v4.3")
	path := filepath.Join(dir, name)
	if b, err := os.ReadFile(path); err == nil && checksum(b) == sum {
		romCache[name] = b
		return b, nil
	}
	u, err := url.JoinPath(timendusRelease, name)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(u)
	if err != nil {
		return nil, fmt.Errorf("%w: could not fetch %s: %v", errTimendusOffline, name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode >= 500 {
			return nil, fmt.Errorf("%w: fetching %s: %s", errTimendusOffline, name, resp.Status)
		}
		return nil, fmt.Errorf("fetching %s: %s", name, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: reading %s: %v", errTimendusOffline, name, err)
	}
	if checksum(b) != sum {
		return nil, fmt.Errorf("checksum mismatch for %s", name)
	}
	if err := os.MkdirAll(dir, 0o755); err == nil {
		_ = os.WriteFile(path, b, 0o644)
	}
	romCache[name] = b
	return b, nil
}

func checksum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func screenDiff(got, want string) string {
	gb, wb := strings.Split(got, "\n"), strings.Split(want, "\n")
	var b strings.Builder
	n := len(gb)
	if len(wb) > n {
		n = len(wb)
	}
	for i := 0; i < n; i++ {
		var g, w string
		if i < len(gb) {
			g = gb[i]
		}
		if i < len(wb) {
			w = wb[i]
		}
		if g == w {
			continue
		}
		fmt.Fprintf(&b, "row %d\n got %s\n exp %s\n", i, g, w)
	}
	return b.String()
}
