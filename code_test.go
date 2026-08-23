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
	b.WriteString("}\nreturn t[#t], t[1]")

	l := NewState()
	OpenLibraries(l)
	if err := LoadString(l, b.String()); err != nil {
		t.Fatalf("load: %s", err)
	}
	if err := l.ProtectedCall(0, 2, 0); err != nil {
		t.Fatalf("call: %s", err)
	}
	if got, _ := l.ToInteger(-2); got != last {
		t.Errorf("last element: got %d, want %d", got, last)
	}
	if got, _ := l.ToInteger(-1); got != 0 {
		t.Errorf("first element: got %d, want 0", got)
	}
}
