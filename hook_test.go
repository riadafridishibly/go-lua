package lua

import (
	"reflect"
	"testing"
)

// traceLines runs source under a line hook and returns the lines reported, both
// as the hook saw them and as Info reports them for the running frame. The two
// must agree: a hook that can't ask where it is isn't much use.
func traceLines(t *testing.T, source string) (hookLines, infoLines []int) {
	t.Helper()
	l := NewState()
	OpenLibraries(l)
	SetDebugHook(l, func(l *State, ar Debug) {
		hookLines = append(hookLines, ar.CurrentLine)
		f, ok := Stack(l, 0)
		if !ok {
			t.Error("Stack(l, 0) failed inside a line hook")
			return
		}
		d, ok := Info(l, "l", f)
		if !ok {
			t.Error("Info failed inside a line hook")
			return
		}
		infoLines = append(infoLines, d.CurrentLine)
	}, MaskLine, 0)
	if err := DoString(l, source); err != nil {
		t.Fatalf("running chunk: %v", err)
	}
	return hookLines, infoLines
}

func TestLineHookReportsEveryLine(t *testing.T) {
	// Line 1 is empty: the raw string starts with a newline.
	hookLines, infoLines := traceLines(t, `
local x = 2
local y = 3
local z = x + y
`)
	if want := []int{2, 3, 4}; !reflect.DeepEqual(hookLines, want) {
		t.Errorf("hook lines = %v, want %v", hookLines, want)
	}
	if !reflect.DeepEqual(infoLines, hookLines) {
		t.Errorf("Info lines = %v, want %v (same as the hook's own report)", infoLines, hookLines)
	}
}

// Entering a function is the case that used to index lineInfo[-1]: the callee's
// pc is still 0, so nothing has been fetched yet.
func TestLineHookAtFunctionEntry(t *testing.T) {
	hookLines, infoLines := traceLines(t, `
local function double(n)
	return n * 2
end
local r = double(21)
assert(r == 42)
`)
	// 4: the closure is built at the function's `end`, 5: the call, 3: the
	// callee's body, 6: the assert. Returning doesn't re-report line 5, because
	// the call's result lands straight in r with no instruction of its own.
	// Reference Lua traces the same sequence.
	if want := []int{4, 5, 3, 6}; !reflect.DeepEqual(hookLines, want) {
		t.Errorf("hook lines = %v, want %v", hookLines, want)
	}
	if !reflect.DeepEqual(infoLines, hookLines) {
		t.Errorf("Info lines = %v, want %v (same as the hook's own report)", infoLines, hookLines)
	}
}

// A backward jump re-reports a line even though it hasn't changed.
func TestLineHookRepeatsOnLoopBack(t *testing.T) {
	hookLines, _ := traceLines(t, `
local n = 0
for i = 1, 3 do n = n + i end
`)
	count := 0
	for _, line := range hookLines {
		if line == 3 {
			count++
		}
	}
	if count < 3 {
		t.Errorf("line 3 reported %d times, want at least 3 (once per iteration); lines = %v", count, hookLines)
	}
}

// The hook must not disturb the pc it borrows, or execution resumes in the
// wrong place.
func TestLineHookPreservesExecution(t *testing.T) {
	l := NewState()
	OpenLibraries(l)
	SetDebugHook(l, func(l *State, ar Debug) {}, MaskLine, 0)
	if err := DoString(l, `
		local total = 0
		for i = 1, 10 do
			if i % 2 == 0 then total = total + i end
		end
		assert(total == 30, "got "..tostring(total))
	`); err != nil {
		t.Fatalf("running chunk under a line hook: %v", err)
	}
}
