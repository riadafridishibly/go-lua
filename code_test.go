package lua

import (
	"strconv"
	"strings"
	"testing"
)

// TestEncodeConstantBeyondBx covers a constant index too large for LOADK's Bx
// field. EncodeConstant emitted opLoadConstant with Bx 0 instead of
// opLoadConstantEx, so the register got constant 0 and the trailing EXTRAARG
// reached the dispatch loop, which panics on it.
func TestEncodeConstantBeyondBx(t *testing.T) {
	last := maxArgBx + 10
	var b strings.Builder
	b.WriteString("local t = {")
	for i := 0; i <= last; i++ {
		b.WriteString(strconv.Itoa(i))
		b.WriteByte(',')
	}
	// Positions 1..last+1 hold the values 0..last, so the element at position
	// maxArgBx+1 also has a constant index past Bx, and a value distinguishable
	// from the constant 0 the buggy encoding loads.
	wide := maxArgBx + 1
	b.WriteString("}\nreturn t[#t], t[" + strconv.Itoa(wide) + "]")

	l := NewState()
	OpenLibraries(l)
	if err := LoadString(l, b.String()); err != nil {
		t.Fatalf("load: %s", err)
	}
	if err := l.ProtectedCall(0, 2, 0); err != nil {
		t.Fatalf("call: %s", err)
	}
	if got, ok := l.ToInteger(-2); !ok || got != last {
		t.Errorf("last element: got %d (ok = %v), want %d", got, ok, last)
	}
	if got, ok := l.ToInteger(-1); !ok || got != wide-1 {
		t.Errorf("element %d: got %d (ok = %v), want %d", wide, got, ok, wide-1)
	}
}
