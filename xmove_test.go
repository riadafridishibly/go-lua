package lua

import "testing"

// newTestThread creates a second thread sharing l's global state. go-lua doesn't
// register the coroutine library yet, so there's no exported way to make one.
func newTestThread(l *State) *State {
	t := &State{allowHook: true, global: l.global, nonYieldableCallCount: 1}
	t.initializeStack()
	return t
}

func TestXMove(t *testing.T) {
	l := NewState()
	source := newTestThread(l)

	l.PushString("keep")
	source.PushString("stay")
	source.PushNumber(2)
	source.PushBoolean(true)

	XMove(source, l, 2)

	if got, want := source.Top(), 1; got != want {
		t.Errorf("source top = %d, want %d", got, want)
	}
	if got, want := l.Top(), 3; got != want {
		t.Fatalf("destination top = %d, want %d", got, want)
	}
	if got, ok := source.ToString(-1); !ok || got != "stay" {
		t.Errorf("value left behind = %q (ok = %t), want \"stay\"", got, ok)
	}
	if got, ok := l.ToString(-3); !ok || got != "keep" {
		t.Errorf("pre-existing value = %q (ok = %t), want \"keep\"", got, ok)
	}
	// The number was below the boolean on the source, and must stay below it.
	if got, ok := l.ToNumber(-2); !ok || got != 2 {
		t.Errorf("moved number = %v (ok = %t), want 2", got, ok)
	}
	if !l.ToBoolean(-1) {
		t.Error("moved boolean = false, want true")
	}
}

func TestXMoveToSelfIsNoOp(t *testing.T) {
	l := NewState()
	l.PushString("a")
	l.PushString("b")

	XMove(l, l, 2)

	if got, want := l.Top(), 2; got != want {
		t.Fatalf("top = %d, want %d", got, want)
	}
	if got, ok := l.ToString(-1); !ok || got != "b" {
		t.Errorf("top of stack = %q (ok = %t), want \"b\"", got, ok)
	}
}

func TestXMoveNothing(t *testing.T) {
	l := NewState()
	source := newTestThread(l)
	source.PushString("stay")

	XMove(source, l, 0)

	if got, want := source.Top(), 1; got != want {
		t.Errorf("source top = %d, want %d", got, want)
	}
	if got, want := l.Top(), 0; got != want {
		t.Errorf("destination top = %d, want %d", got, want)
	}
}

func TestXMoveMovesThreadIdentity(t *testing.T) {
	l := NewState()
	source := newTestThread(l)

	source.PushThread()
	XMove(source, l, 1)

	if got := l.ToThread(-1); got != source {
		t.Errorf("moved thread = %p, want %p", got, source)
	}
}

// Setting and reading a debug hook goes through XMove, since the hooks are held
// in a registry table keyed by the thread they belong to. The mask is left empty
// so that nothing actually fires; see TestDebugCountHookFires for that.
func TestDebugHookRoundTrip(t *testing.T) {
	testString(t, `
		local f = function () end
		debug.sethook(f, "")
		local hook = debug.gethook()
		assert(hook == f, "gethook should return the function given to sethook")
		debug.sethook()
		assert(debug.gethook() == nil, "clearing the hook should leave none behind")
	`)
}

// A count hook exercises the same thread-keyed registry from the other side: the
// VM has to find the hook again on every instruction to call it.
func TestDebugCountHookFires(t *testing.T) {
	testString(t, `
		local calls = 0
		debug.sethook(function () calls = calls + 1 end, "", 1)
		local x = 0
		for i = 1, 10 do x = x + i end
		debug.sethook()
		assert(x == 55, "loop should still compute its result, got "..tostring(x))
		assert(calls > 0, "count hook should have fired at least once")
	`)
}
