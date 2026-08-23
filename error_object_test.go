package lua

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// runLua runs src in a fresh state with the standard libraries open, failing the
// test if it errors. It runs on its own goroutine because a regression in the
// error path can loop forever rather than return, and a bare call would wedge
// the whole package instead of reporting one case.
func runLua(t *testing.T, src string) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("panic: %v", r)
			}
		}()
		l := NewState()
		OpenLibraries(l)
		done <- DoString(l, src)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("%s\n  %s", src, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out, likely looping in the error path: %s", src)
	}
}

// TestErrorObjectSurvivesProtectedCall covers error objects that are not
// strings. errorMessage used to render them with CheckString, which raises on a
// non-string and so replaced the object with a "string expected" message.
func TestErrorObjectSurvivesProtectedCall(t *testing.T) {
	for _, src := range []string{
		`local ok, e = pcall(function() error({code = 7}) end)
		 assert(ok == false and type(e) == "table" and e.code == 7)`,
		`local ok, e = pcall(function() error(nil) end)
		 assert(ok == false and e == nil)`,
		`local ok, e = pcall(error)
		 assert(ok == false and e == nil)`,
		`local ok, e = pcall(function() error(true) end)
		 assert(ok == false and e == true)`,
		`local ok, e = pcall(function() error(print) end)
		 assert(ok == false and e == print)`,
		// A __tostring metamethod renders the Go-side error text without
		// disturbing the object the protected caller receives.
		`local mt = {__tostring = function() return "rendered" end}
		 local obj = setmetatable({}, mt)
		 local ok, e = pcall(function() error(obj) end)
		 assert(ok == false and e == obj and tostring(e) == "rendered")`,
	} {
		runLua(t, src)
	}
}

// TestErrorPositionPrefix checks that only a real string message picks up the
// "chunk:line:" prefix. IsString accepts numbers by coercion, so error(42) used
// to come back as the string "42" with a prefix glued on.
func TestErrorPositionPrefix(t *testing.T) {
	for _, src := range []string{
		`local ok, e = pcall(function() error("boom") end)
		 assert(ok == false and type(e) == "string" and e:sub(-4) == "boom" and e ~= "boom")`,
		`local ok, e = pcall(function() error("boom", 0) end)
		 assert(ok == false and e == "boom")`,
		`local ok, e = pcall(function() error(42) end)
		 assert(ok == false and e == 42 and type(e) == "number")`,
		`local ok, e = pcall(function() error(42, 0) end)
		 assert(ok == false and e == 42)`,
	} {
		runLua(t, src)
	}
}

// TestAssertMessageObject checks that assert forwards its message the way error
// at level 1 would: a string is prefixed with the position, anything else is
// raised untouched. It used to run the message through OptString, which raises
// on a non-string.
func TestAssertMessageObject(t *testing.T) {
	for _, src := range []string{
		`local ok, e = pcall(function() assert(false, {tag = "x"}) end)
		 assert(ok == false and type(e) == "table" and e.tag == "x")`,
		`local ok, e = pcall(function() assert(nil, 42) end)
		 assert(ok == false and e == 42 and type(e) == "number")`,
		`local ok, e = pcall(function() assert(false) end)
		 assert(ok == false and type(e) == "string" and e:sub(-17) == "assertion failed!")`,
		`local ok, e = pcall(function() assert(false, "boom") end)
		 assert(ok == false and type(e) == "string" and e:sub(-4) == "boom" and e ~= "boom")`,
		// A true condition returns every argument, and a missing condition is
		// still an argument error rather than a silent pass.
		`local a, b, c = assert(1, 2, 3)
		 assert(a == 1 and b == 2 and c == 3)`,
		`assert(pcall(assert) == false)`,
	} {
		runLua(t, src)
	}
}

// TestXpcallCallsItsHandler covers the errorFunction index. It was stored as an
// API index but read as a raw stack slot, so xpcall(f, h) called whatever sat in
// slot 1 -- usually the running chunk -- which re-entered itself and looped.
func TestXpcallCallsItsHandler(t *testing.T) {
	for _, src := range []string{
		`local ok, e = xpcall(function() error("inner") end, function(m) return "handled:" .. m end)
		 assert(ok == false and e:sub(1, 8) == "handled:" and e:sub(-5) == "inner")`,
		`local ok, e = xpcall(function() error({n = 9}) end, function(m) return m.n end)
		 assert(ok == false and e == 9)`,
		`local ok, v = xpcall(function(a, b) return a + b end, function(m) return m end, 3, 4)
		 assert(ok == true and v == 7)`,
		`local ok, e = xpcall(function() local t; return t.x end, function(m) return type(m) end)
		 assert(ok == false and e == "string")`,
		// An error raised inside the handler is reported as such, not retried.
		`local ok, e = xpcall(function() error("a") end, function() error("b") end)
		 assert(ok == false and e == "error in error handling")`,
		`local ok, e = xpcall(function() error("a") end, "not a function")
		 assert(ok == false and e == "error in error handling")`,
	} {
		runLua(t, src)
	}
}

// TestProtectedCallHandlerIndexForms checks that ProtectedCall resolves its
// error function through the same index rules as every other API entry point.
func TestProtectedCallHandlerIndexForms(t *testing.T) {
	for _, index := range []int{-2, 1} {
		l := NewState()
		OpenLibraries(l)
		called := false
		l.PushGoFunction(func(l *State) int {
			called = true
			l.PushString("handled")
			return 1
		})
		LoadString(l, `error("boom")`)
		if err := l.ProtectedCall(0, 1, index); err == nil {
			t.Errorf("index %d: expected an error", index)
		}
		if !called {
			t.Errorf("index %d: error handler was not called", index)
		}
		if s, ok := l.ToString(-1); !ok || s != "handled" {
			t.Errorf("index %d: got %q, want the handler's result", index, s)
		}
	}
}

// TestErrorTextForUnrenderableObject checks the PUC fallback for an object that
// has no string form at all.
func TestErrorTextForUnrenderableObject(t *testing.T) {
	l := NewState()
	OpenLibraries(l)
	err := DoString(l, `error(setmetatable({}, {__tostring = function() return {} end}))`)
	if err == nil {
		t.Fatal("expected an error")
	}
	if want := "(error object is a table value)"; !strings.HasSuffix(err.Error(), want) {
		t.Errorf("got %q, want it to end with %q", err.Error(), want)
	}
	if l.TypeOf(-1) != TypeTable {
		t.Errorf("got a %s on the stack, want the original table", TypeNameOf(l, -1))
	}
}
