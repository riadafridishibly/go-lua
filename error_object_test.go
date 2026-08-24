package lua

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// luaTestTimeout is how long one case may run before the harness gives up on
// it. The interpreter-side bail fires first, so a looping case stops burning a
// core before the harness reports it.
const luaTestTimeout = 10 * time.Second

// newTestState returns a fresh state with the standard libraries open and a
// count hook that abandons the goroutine once deadline passes. Interpreter
// dispatch has no cancellation point, and l.protect turns every panic into a
// Lua error that an enclosing pcall can swallow, so raising cannot break a loop
// in the error path. runtime.Goexit can: recover reports nil while it unwinds,
// so nothing inside the VM absorbs it.
func newTestState(deadline time.Time) *State {
	l := NewState()
	OpenLibraries(l)
	SetDebugHook(l, func(*State, Debug) {
		if time.Now().After(deadline) {
			runtime.Goexit()
		}
	}, MaskCount, 100000)
	return l
}

// runIsolated runs f against a fresh state on its own goroutine, because a
// regression in the error path can loop forever rather than return, and a bare
// call would wedge the whole package instead of reporting one case. f reports
// its own failures with t.Errorf: t.Fatalf belongs to the test goroutine.
func runIsolated(t *testing.T, what string, f func(l *State)) {
	t.Helper()
	done := make(chan any, 1)
	go func() {
		finished := false
		defer func() {
			if r := recover(); r != nil {
				done <- r
			} else if finished {
				done <- nil
			}
			// The deadline hook sends nothing, leaving the receive below to
			// report the timeout after the goroutine has already stopped.
		}()
		f(newTestState(time.Now().Add(luaTestTimeout)))
		finished = true
	}()
	select {
	case r := <-done:
		if r != nil {
			t.Errorf("%s\n  panic: %v", what, r)
		}
	case <-time.After(luaTestTimeout + 2*time.Second):
		t.Fatalf("timed out, likely looping in the error path: %s", what)
	}
}

// doString runs src in an isolated state and returns the resulting error.
func doString(t *testing.T, src string) (err error) {
	t.Helper()
	runIsolated(t, src, func(l *State) { err = DoString(l, src) })
	return err
}

// runLua runs src with doString, failing the test if it errors.
func runLua(t *testing.T, src string) {
	t.Helper()
	if err := doString(t, src); err != nil {
		t.Errorf("%s\n  %s", src, err)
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

// TestAssertMessageFollowsLua52 checks that assert builds its message the way
// PUC 5.2.2 does, with luaL_optstring: a missing or nil message becomes the
// default, a number is coerced, and anything else is an argument error. 5.3
// raises the message object untouched instead, which would leave a 5.2 script
// calling assert(cond, maybeNilMsg) with a nil error object.
func TestAssertMessageFollowsLua52(t *testing.T) {
	for _, src := range []string{
		`local ok, e = pcall(function() assert(false, {tag = "x"}) end)
		 assert(ok == false and type(e) == "string" and e:sub(-28) == "(string expected, got table)")`,
		`local ok, e = pcall(function() assert(false, nil) end)
		 assert(ok == false and type(e) == "string" and e:sub(-17) == "assertion failed!")`,
		`local ok, e = pcall(function() assert(nil, 42) end)
		 assert(ok == false and type(e) == "string" and e:sub(-2) == "42")`,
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
		runIsolated(t, fmt.Sprintf("ProtectedCall with handler index %d", index), func(l *State) {
			called := false
			l.PushGoFunction(func(l *State) int {
				called = true
				l.PushString("handled")
				return 1
			})
			if err := LoadString(l, `error("boom")`); err != nil {
				t.Errorf("index %d: load: %s", index, err)
				return
			}
			if err := l.ProtectedCall(0, 1, index); err == nil {
				t.Errorf("index %d: expected an error", index)
			}
			if !called {
				t.Errorf("index %d: error handler was not called", index)
			}
			if s, ok := l.ToString(-1); !ok || s != "handled" {
				t.Errorf("index %d: got %q, want the handler's result", index, s)
			}
		})
	}
}

// TestErrorTextForUnrenderableObject checks the PUC fallback for an object that
// has no string form at all.
func TestErrorTextForUnrenderableObject(t *testing.T) {
	const src = `error(setmetatable({}, {__tostring = function() return {} end}))`
	runIsolated(t, src, func(l *State) {
		err := DoString(l, src)
		if err == nil {
			t.Errorf("%s: expected an error", src)
			return
		}
		if want := "(error object is a table value)"; !strings.HasSuffix(err.Error(), want) {
			t.Errorf("got %q, want it to end with %q", err.Error(), want)
		}
		if l.TypeOf(-1) != TypeTable {
			t.Errorf("got a %s on the stack, want the original table", TypeNameOf(l, -1))
		}
	})
}

// TestRaisingToStringLeavesErrorObjectAlone covers an error object whose
// __tostring raises. Rendering the Go-side error text runs that metamethod, so
// it must run protected and with the message handler detached: a raise there
// must neither replace the object the protected caller receives nor call the
// handler a second time.
func TestRaisingToStringLeavesErrorObjectAlone(t *testing.T) {
	for _, src := range []string{
		`local obj = setmetatable({}, {__tostring = function() error("inner") end})
		 local ok, e = pcall(function() error(obj) end)
		 assert(ok == false and e == obj, "pcall returned a " .. type(e))`,
		`local obj
		 obj = setmetatable({}, {__tostring = function() error(obj) end})
		 local n = 0
		 local ok, e = xpcall(function() error(obj) end, function(m) n = n + 1; return m end)
		 assert(ok == false and e == obj, "xpcall returned a " .. type(e))
		 assert(n == 1, "handler ran " .. n .. " times, want 1")`,
	} {
		runLua(t, src)
	}
}

// TestErrorTextForObjectWithoutToString covers the Go-side error text for an
// object with no __tostring. ToStringMeta renders such an object as
// "table: 0x...", an address that differs between runs, so the type-name
// fallback has to apply whenever there is no __tostring at all.
func TestErrorTextForObjectWithoutToString(t *testing.T) {
	for src, want := range map[string]string{
		`error({})`:    "(error object is a table value)",
		`error(print)`: "(error object is a function value)",
		`error(setmetatable({}, {__tostring = function() error("x") end}))`: "(error object is a table value)",
		`error(42)`: "42",
		`error(setmetatable({}, {__tostring = function() return "ok" end}))`: "ok",
	} {
		err := doString(t, src)
		if err == nil {
			t.Errorf("%s: expected an error", src)
			continue
		}
		if !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: got %q, want it to end with %q", src, err, want)
		}
	}
}
