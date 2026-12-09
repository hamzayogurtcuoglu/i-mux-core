package vt

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// historyLines is the content of the history benchmark: 80-column lines of plain and colored
// text, as an agent's transcript.
func historyLines(n int) []byte {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i%3 == 0 {
			fmt.Fprintf(&b, "\x1b[38;5;%dm%-6d\x1b[0m the quick brown fox jumps over the lazy dog, line %07d ok\r\n", i%256, i, i)
		} else {
			fmt.Fprintf(&b, "%-6d the quick brown fox jumps over the lazy dog and the pane keeps it, %07d\r\n", i, i)
		}
	}
	return []byte(b.String())
}

// BenchmarkHistoryMemory reports the heap a full 50000-line history of 80-column lines takes
// (ARCHITECTURE.md §10's memory target).
func BenchmarkHistoryMemory(b *testing.B) {
	data := historyLines(52000)
	for range b.N {
		runtime.GC()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		t := NewTerminal(80, 24, 50000)
		_, _ = t.Write(data)
		runtime.GC()
		runtime.ReadMemStats(&m1)
		lines := t.Screen.Grid.HSize + t.Screen.Grid.Sy
		b.ReportMetric(float64(m1.HeapAlloc-m0.HeapAlloc)/float64(lines), "bytes/line")
		b.ReportMetric(float64(m1.HeapAlloc-m0.HeapAlloc)/(1<<20), "MiB")
		runtime.KeepAlive(t)
	}
}

// TestHistoryMemory (C12.16): a full history keeps no spare lines, and of the memory
// benchmark's lines (79 columns of 80, a third of them in colour) 50000 take at most 476 bytes a
// line of Go heap: the cells (80 of 5 bytes, 416 as allocated) and a 56-byte line. tmux's take
// about 456: the same cells and malloc's 16 bytes, a 40-byte line.
func TestHistoryMemory(t *testing.T) {
	line := func(i int) []byte {
		b := make([]byte, 0, 90)
		if i%3 == 0 {
			b = fmt.Appendf(b, "\x1b[3%dm", 1+i%7)
		}
		for j := range 79 {
			b = append(b, byte('a'+(i+j)%26))
		}
		if i%3 == 0 {
			b = append(b, "\x1b[0m"...)
		}
		return append(b, '\r', '\n')
	}
	for _, limit := range []int{2000, 10000, 50000} {
		runtime.GC()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		term := NewTerminal(80, 24, limit)
		for i := 0; term.Screen.Grid.HSize < limit; i++ {
			_, _ = term.Write(line(i))
		}
		runtime.GC()
		runtime.ReadMemStats(&m1)
		gd := term.Screen.Grid
		if spare := cap(gd.lines) - len(gd.lines); spare != 0 {
			t.Errorf("history-limit %d: full, with %d spare lines", limit, spare)
		}
		perLine := float64(m1.HeapAlloc-m0.HeapAlloc) / float64(gd.HSize+gd.Sy)
		if limit == 50000 && perLine > 476 {
			t.Errorf("history-limit %d: %.1f bytes a line, want at most 476", limit, perLine)
		}
		runtime.KeepAlive(term)
	}
}
