package vt

import (
	"fmt"
	"strings"
	"testing"
)

// redBlock is a sixel image 20×42 pixels in one colour, with raster attributes saying 20×40: two
// cells of 16×32, three of 10×20.
const redBlock = "\x1bPq\"1;1;20;40#0;2;100;0;0#0!20~-!20~-!20~-!20~-!20~-!20~-!20~\x1b\\"

// sixelTerm is a pane's terminal that keeps images, in a store of its own.
func sixelTerm(cols, rows int) *Terminal {
	t := NewTerminal(cols, rows, 100)
	t.EnableImages(NewImageStore())
	return t
}

func images(t *Terminal) string {
	var out []string
	for _, im := range t.Screen.Images() {
		x, y := im.Data.Size()
		out = append(out, fmt.Sprintf("%d,%d %dx%d (%dx%d)", im.X, im.Y, im.Sx, im.Sy, x, y))
	}
	return strings.Join(out, " ")
}

// TestSixelEncodedAsTmux checks the image tmux 3.8 built with sixel sent a client with 10×20
// pixel cells for redBlock (decoded with 16×32 cells), byte for byte.
func TestSixelEncodedAsTmux(t *testing.T) {
	term := sixelTerm(40, 10)
	write(term, "ab\r\n"+redBlock+"XY")
	if got, want := images(term), "0,1 2x2 (20x42)"; got != want {
		t.Fatalf("images %q, want %q", got, want)
	}
	if term.Screen.Cx != 2 || term.Screen.Cy != 3 {
		t.Errorf("cursor %d,%d, want 2,3 (the line below the image, then XY)", term.Screen.Cx, term.Screen.Cy)
	}
	im := term.Screen.Images()[0]
	n := im.Data.Scale(10, 20, 0, 0, im.Sx, im.Sy, false)
	got := string(n.Print(im.Data))
	want := "\x1bP9;0q\"1;1;12;25#0;2;100;0;0#0!13~-#0!13~-#0!13~-#0!13~-#0!13F--\x1b\\"
	if got != want {
		t.Errorf("encoded\n%q, want\n%q", got, want)
	}
}

func write(t *Terminal, s string) { _, _ = t.Write([]byte(s)) }

// TestSixelKeptAndRemoved checks what keeps, moves, cuts and removes an image, as tmux's
// screen-write.c and screen.c.
func TestSixelKeptAndRemoved(t *testing.T) {
	for _, tc := range []struct{ name, after, want string }{
		{"kept", "", "0,1 2x2 (20x42)"},
		{"text beside", "\x1b[2;5Hxyz", "0,1 2x2 (20x42)"},
		{"text over", "\x1b[3;2Hx", ""},
		{"text below", "\x1b[4;1Hx", "0,1 2x2 (20x42)"},
		{"UTF-8 over", "\x1b[2;1Hé", "0,1 2x2 (20x42)"},        // not collected: tmux leaves the image
		{"erase line", "\x1b[2;30H\x1b[2K", "0,1 2x2 (20x42)"}, // tmux skips an empty line
		{"erase line with cells", "\x1b[3;5Hz\x1b[3;4H\x1b[K", ""},
		{"erase past its cells", "\x1b[3;5Hz\x1b[3;30H\x1b[K", "0,1 2x2 (20x42)"},
		{"erase line elsewhere", "\x1b[5;1H\x1b[2K", "0,1 2x2 (20x42)"},
		{"erase characters", "\x1b[3;30H\x1b[X", ""},
		{"insert line above", "\x1b[1;1H\x1b[L", ""},
		{"insert line below", "\x1b[4;1H\x1b[L", "0,1 2x2 (20x42)"},
		{"delete character", "\x1b[2;30H\x1b[P", ""},
		{"clear", "\x1b[2J", ""},
		{"clear below", "\x1b[2;1H\x1b[J", ""},
		{"clear below it", "\x1b[4;1H\x1b[J", "0,1 2x2 (20x42)"},
		{"clear above on its line", "\x1b[3;1H\x1b[1J", "0,1 2x2 (20x42)"}, // tmux checks to the line before
		{"clear above from the first line", "\x1b[1;1H\x1b[1J", ""},        // tmux's u_int wraps
		{"scroll one", "\x1b[10;1H\n", "0,0 2x2 (20x42)"},
		{"scroll cut", "\x1b[10;1H\n\n", "0,0 2x1 (32x32)"},
		{"scroll past", "\x1b[10;1H\n\n\n", ""},
		{"scroll region", "\x1b[1;5r\x1b[5;1H\n", ""},
		{"scroll down", "\x1b[T", ""},
		{"reverse index", "\x1b[1;1H\x1bM", ""},
		{"reverse index lower", "\x1b[5;1H\x1bM", "0,1 2x2 (20x42)"},
		{"DECALN", "\x1b#8", ""},
		{"RIS", "\x1bc", ""},
		{"alternate screen", "\x1b[?1049h", ""},
		{"alternate screen and back", "\x1b[?1049h" + redBlock + "\x1b[?1049l", "0,1 2x2 (20x42)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term := sixelTerm(40, 10)
			write(term, "ab\r\n"+redBlock+tc.after)
			if got := images(term); got != tc.want {
				t.Errorf("images %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSixelResizeRemoves(t *testing.T) {
	term := sixelTerm(40, 10)
	write(term, redBlock)
	term.Resize(40, 10)
	if images(term) == "" {
		t.Fatal("a resize to the same size removed the image")
	}
	term.Resize(30, 10)
	if got := images(term); got != "" {
		t.Errorf("images %q after a resize", got)
	}
}

// TestSixelPlaced checks where an image goes: at the cursor, cut to the screen less a line, the
// screen scrolling so that it fits.
func TestSixelPlaced(t *testing.T) {
	big := "\x1bPq#0;2;0;100;0#0" + strings.Repeat("!80~-", 40) + "\x1b\\" // 80×240: 5×8 cells
	for _, tc := range []struct {
		name, before, want string
		cx, cy             int
	}{
		{"at the cursor", "\x1b[2;7H", "6,1 5x8 (80x240)", 0, 9},
		{"a line kept below", "\x1b[3;7H", "6,1 5x8 (80x240)", 0, 9},
		{"scrolled to fit", "\x1b[8;1H", "0,1 5x8 (80x240)", 0, 9},
		{"cut", "\x1b[1;38H", "37,0 3x9 (48x288)", 0, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := 10
			if tc.name == "cut" {
				rows = 10
				big = "\x1bPq#0;2;0;100;0#0" + strings.Repeat("!80~-", 60) + "\x1b\\" // 5×12 cells
			}
			term := sixelTerm(40, rows)
			write(term, tc.before+big)
			if got := images(term); got != tc.want {
				t.Errorf("images %q, want %q", got, tc.want)
			}
			if s := term.Screen; s.Cx != tc.cx || s.Cy != tc.cy {
				t.Errorf("cursor %d,%d, want %d,%d", s.Cx, s.Cy, tc.cx, tc.cy)
			}
		})
	}
}

// TestSixelNotKept checks the images that are not kept: on a screen that keeps none (a popup's),
// with bad parameters, intermediates, bad data, past tmux's limits and past the engine's caps.
// TestSixelTerminalImages checks a client's terminal (TerminalImages), on which the difftests
// compare what tmux and the engine send: an image stays where it was drawn, the cursor too,
// until text or an erase covers its cells, or another image covers it all.
func TestSixelTerminalImages(t *testing.T) {
	red := "\x1bPq#0;2;100;0;0#0" + strings.Repeat("!20~-", 8) + "\x1b\\" // 20×48: 2×2 cells
	for _, tc := range []struct{ name, after, want string }{
		{"kept", "", "4,1 2x2 (20x48)"},
		{"text beside", "\x1b[2;7Hy\x1b[5;5Hy", "4,1 2x2 (20x48)"},
		{"text over", "\x1b[3;6Hx", ""},
		{"erase beside", "\x1b[2;7H\x1b[K\x1b[5;1H\x1b[K", "4,1 2x2 (20x48)"},
		{"erase to the end of the line", "\x1b[2;3H\x1b[K", ""},
		{"erase the line", "\x1b[3;30H\x1b[2K", ""},
		{"erase to the start of the screen", "\x1b[2;5H\x1b[1J", ""},
		{"erase below", "\x1b[4;1H\x1b[J", "4,1 2x2 (20x48)"},
		{"erase from above", "\x1b[1;30H\x1b[J", ""},
		{"drawn again", "\x1b[2;5H" + red, "4,1 2x2 (20x48)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term := sixelTerm(40, 10)
			term.Screen.TerminalImages = true
			write(term, "\x1b[2;5H"+red)
			if s := term.Screen; s.Cx != 4 || s.Cy != 1 {
				t.Errorf("cursor %d,%d, want 4,1", s.Cx, s.Cy)
			}
			write(term, tc.after)
			if got := images(term); got != tc.want {
				t.Errorf("images %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSixelNotKept(t *testing.T) {
	popup := NewTerminal(40, 10, 0)
	write(popup, redBlock)
	if got := images(popup); got != "" {
		t.Errorf("a popup's terminal kept %q", got)
	}
	for _, tc := range []struct{ name, seq string }{
		{"bad parameter", "\x1bP0;99999999999q#0~\x1b\\"},
		{"intermediate", "\x1bP!q#0~\x1b\\"},
		{"no pixels", "\x1bPq#0;2;1;2;3\x1b\\"},
		{"bad byte", "\x1bPq#0~ ~\x1b\\"},
		{"bad colour", "\x1bPq#0;3;1;2;3~\x1b\\"},
		{"too many registers", "\x1bPq#1025~\x1b\\"},
		{"too wide (tmux)", "\x1bPq#0!10001~\x1b\\"},
		{"said too wide (tmux)", "\x1bPq\"1;1;10001;6#0~\x1b\\"},
		{"said too big (cap)", "\x1bPq\"1;1;4000;4000#0~\x1b\\"},
		{"too big (cap)", "\x1bPq#0" + strings.Repeat("!4000~-", 400) + "\x1b\\"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term := sixelTerm(40, 10)
			write(term, tc.seq)
			if got := images(term); got != "" {
				t.Errorf("kept %q", got)
			}
		})
	}
	// Just under the cap is kept.
	term := sixelTerm(400, 100)
	term.XPixel, term.YPixel = 10, 20
	write(term, "\x1bPq\"1;1;3840;2160#0"+strings.Repeat("!3840~-", 360)+"\x1b\\")
	if got, want := images(term), "0,0 384x99 (3840x1980)"; got != want {
		t.Errorf("a 4K image: %q, want %q", got, want)
	}
}

// TestImageStoreLimit checks tmux's limit across panes: the twentieth image frees the oldest,
// whichever pane it is on, and the engine's cap on the pixels of all of them.
func TestImageStoreLimit(t *testing.T) {
	st := NewImageStore()
	a, b := NewTerminal(40, 100, 0), NewTerminal(40, 100, 0)
	a.EnableImages(st)
	b.EnableImages(st)
	small := "\x1bPq#0;2;1;2;3#0~\x1b\\"
	write(a, small)
	for range 19 {
		write(b, small)
	}
	if n := st.Len(); n != MaxImages-1 {
		t.Errorf("the store holds %d images, want %d", n, MaxImages-1)
	}
	if got := images(a); got != "" {
		t.Errorf("the oldest image, on another pane, is still there: %q", got)
	}
	if n := len(b.Screen.Images()); n != 19 {
		t.Errorf("%d images on the second pane, want 19", n)
	}
	b.Screen.FreeImages()
	if n := st.Len(); n != 0 {
		t.Errorf("the store holds %d images after their pane went", n)
	}

	big := "\x1bPq\"1;1;3840;2160#0;2;1;2;3#0" + strings.Repeat("!3840~-", 360) + "\x1b\\"
	c := NewTerminal(400, 1000, 0)
	c.XPixel, c.YPixel = 10, 20
	c.EnableImages(st)
	for range 5 {
		write(c, big)
	}
	if n := st.Len(); n != 4 {
		t.Errorf("the store holds %d images of a 4K screen, want 4", n)
	}
}

// FuzzSixel decodes arbitrary sixel data, then cuts, scales and encodes it again: nothing
// panics, and nothing passes the caps.
func FuzzSixel(f *testing.F) {
	for _, s := range []string{
		"q\"1;1;20;40#0;2;100;0;0#0!20~-!20~-!20~", "q#0;1;360;100;100#1;2;0;0;0#0~~$#1??~~-~", "q!3@-!4A$#3B",
		"q\"1;1;99;99", "q#4294967297;2;1;1;1~", "q!0~", "q-----~",
	} {
		f.Add([]byte(s), uint8(3), uint8(7))
	}
	f.Fuzz(func(t *testing.T, data []byte, xp, yp uint8) {
		si := ParseSixel(data, 0, 1+int(xp)%20, 1+int(yp)%40)
		if si == nil {
			return
		}
		if x, y := si.Size(); x*y > MaxImagePixels || x > sixelWidthLimit || y > sixelHeightLimit {
			t.Fatalf("an image of %dx%d pixels was kept", x, y)
		}
		cx, cy := si.SizeInCells()
		if n := si.Scale(1+int(yp)%15, 1+int(xp)%30, cx/3, cy/2, cx, cy, false); n != nil {
			_ = n.Print(si)
		}
		_ = si.Print(nil)
	})
}
