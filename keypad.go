// Copyright 2014 Eric Holmes.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package chip8

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/nsf/termbox-go"
)

// Keypad represents a CHIP-8 Keypad.
type Keypad interface {
	// Pressed reports whether key is currently down. It must not block.
	Pressed(key byte) bool

	// ReadByte waits for input on the keyboard and returns the key that was
	// pressed.
	ReadByte() (byte, error)
}

// keyHeld is how long Pressed stays true. Terminals only send key-down and repeats.
const keyHeld = 100 * time.Millisecond

type nullKeypad struct{}

func (nullKeypad) Pressed(byte) bool { return false }

func (nullKeypad) ReadByte() (byte, error) {
	return 0x00, errors.New("null keypad not usable")
}

// NullKeypad is a Keypad that reports no keys and returns an error from ReadByte.
var NullKeypad Keypad = nullKeypad{}

// TermboxKeypad maps a terminal keyboard onto the CHIP-8 keypad.
type TermboxKeypad struct {
	mu     sync.Mutex
	last   [16]time.Time
	events chan keyPress
}

type keyPress struct {
	key byte
	err error
}

func NewTermboxKeypad() *TermboxKeypad {
	k := &TermboxKeypad{events: make(chan keyPress, 16)}
	go k.poll()
	return k
}

// poll is the only caller of termbox.PollEvent.
func (k *TermboxKeypad) poll() {
	for {
		event := termbox.PollEvent()
		if event.Type != termbox.EventKey {
			continue
		}
		if event.Ch == escapeKey {
			k.events <- keyPress{err: ErrQuit}
			continue
		}
		key, ok := keyMap[event.Ch]
		if !ok {
			k.send(keyPress{err: fmt.Errorf("unknown key: %v", event.Ch)})
			continue
		}
		k.mu.Lock()
		k.last[key] = time.Now()
		k.mu.Unlock()
		k.send(keyPress{key: key})
	}
}

func (k *TermboxKeypad) send(ev keyPress) {
	select {
	case k.events <- ev:
	default:
	}
}

func (k *TermboxKeypad) ReadByte() (byte, error) {
	ev := <-k.events
	return ev.key, ev.err
}

func (k *TermboxKeypad) Pressed(key byte) bool {
	if key >= 16 {
		return false
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return !k.last[key].IsZero() && time.Since(k.last[key]) <= keyHeld
}

var keyMap = map[rune]byte{
	'1': 0x01, '2': 0x02, '3': 0x03, '4': 0x0C,
	'q': 0x04, 'w': 0x05, 'e': 0x06, 'r': 0x0D,
	'a': 0x07, 's': 0x08, 'd': 0x09, 'f': 0x0E,
	'z': 0x0A, 'x': 0x00, 'c': 0x0B, 'v': 0x0F,
}

var escapeKey = '0'
