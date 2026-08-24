[![Test](https://github.com/riadafridishibly/go-lua/actions/workflows/test.yml/badge.svg)](https://github.com/riadafridishibly/go-lua/actions/workflows/test.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/riadafridishibly/go-lua.svg)](https://pkg.go.dev/github.com/riadafridishibly/go-lua)

A Lua VM in pure Go
===================

go-lua is a port of the Lua 5.2 VM to pure Go. It is compatible with binary files dumped by `luac`, from the [Lua reference implementation](http://www.lua.org/).

The motivation is to enable simple scripting of Go applications. For example, it is used to describe flows in [Shopify's](http://www.shopify.com/) load generation tool, Genghis.

Fork changes
------------

This is a fork of [Shopify/go-lua](https://github.com/Shopify/go-lua). The module is renamed to
`github.com/riadafridishibly/go-lua`; everything below is the complete list of behavioural differences.

### Error path

The error path is corrected so that a raised value survives `pcall` intact:

- **Non-string error objects survive a raise.** `errorMessage` rendered the object with `CheckString`, which
  raises on anything but a string and so replaced the object with a `string expected, got table` message.
  It now renders the text without consuming the value. A `__tostring` metamethod is honoured, but it is Lua
  code that can itself raise, so it runs protected and with the message handler detached: an error inside it
  neither replaces the object being propagated nor calls the handler a second time. Objects with no
  `__tostring`, and metamethods that fail or return a non-string, fall back to `(error object is a %s value)`
  rather than to a rendered heap address.
- **`xpcall` calls the handler it was given.** `ProtectedCallWithContinuation` stored `errorFunction` as an API
  index, but `errorMessage` reads it as a raw `l.stack` slot. `xpcall` passes index 1, so the handler resolved to
  whatever sat near the stack bottom — usually the running chunk, which re-entered itself and looped forever.
- **`error(v)` prefixes the position only for a real string.** The guard was `IsString`, which accepts numbers by
  coercion, so `error(42)` came back as `"chunk:1: 42"`. It is now `TypeOf(1) == TypeString`, and `error(42)`
  returns the number `42`.

The official Lua 5.2.2 suite shows an identical pass/fail set before and after these changes. The files still
failing need the pattern engine, coroutines, or `io`, none of which go-lua implements.

### Other fixes

- **A constant index too large for `Bx` emits `LOADKX`.** `EncodeConstant` split such an index across a trailing
  `EXTRAARG` but emitted `LOADK`, whose handler does not consume the follower. The register got constant 0 and
  the orphaned `EXTRAARG` reached the dispatch loop, which panics on it. It now emits `opLoadConstantEx`, as
  PUC's `luaK_codek` does. A table constructor with more than 262143 constants is enough to hit it.
- **Line hooks no longer panic at function entry.** `traceExecution` indexed `lineInfo[savedPC-1]` while
  `savedPC` was still 0, so entering a function with `MaskLine` armed panicked with `index out of range [-1]`,
  and `currentLine` reported the previous instruction's line to anything calling `Info` from inside a hook.
  `savedPC` is now advanced for the duration of the trace, as `callHook` already did, and line traces match
  reference Lua.
- **`XMove` is implemented.** Both call sites in `debug.go` stood behind an unconditional panic, so
  `debug.gethook` and `debug.sethook` could not take their optional thread argument — there was no way to get a
  thread onto the stack holding the weak-keyed `_HKEY` registry table.

Usage
-----

go-lua is intended to be used as a Go package. It does not include a command to run the interpreter. To start using the library, run:
```sh
go get github.com/riadafridishibly/go-lua
```

To develop & test go-lua, you'll also need the official [Lua test suite](http://www.lua.org/tests/). It isn't
checked into this repository; fetch it with:
```sh
./scripts/fetch-lua-tests.sh
```

That downloads `lua-5.2.2-tests.tar.gz` from lua.org, verifies it against `testdata/lua-tests.sha256`, extracts it
to `testdata/lua-tests/5.2.2/`, and applies `testdata/patches/5.2.patch`, which removes the cases go-lua doesn't
support yet. Patches are matched on the exact version first (`5.2.2.patch`), then on the minor version
(`5.2.patch`). Fetched suites are gitignored.

To run against another version, pass it to the script and to the tests:
```sh
./scripts/fetch-lua-tests.sh 5.3.4
LUA_TESTS_VERSION=5.3.4 go test ./...
```
go-lua targets Lua 5.2, so suites from later versions are expected to fail broadly. If no patch exists for a
version, the suite runs unmodified.

Tests that need the suite skip cleanly when it hasn't been fetched. Tests that shell out to `luac` additionally
need a Lua **5.2** compiler, since that's the bytecode dialect go-lua reads and writes; they skip when `luac` is
missing or is a different version. Set `LUAC` to point at a specific binary if 5.2's isn't first on your `PATH`.

You can then develop with the usual Go commands, e.g.:
```sh
go build
go test -cover
```

A simple example that loads & runs a Lua script is:
```go
package main

import "github.com/riadafridishibly/go-lua"

func main() {
  l := lua.NewState()
  lua.OpenLibraries(l)
  if err := lua.DoFile(l, "hello.lua"); err != nil {
    panic(err)
  }
}
```

Status
------

go-lua has been used in production in Shopify's load generation tool, Genghis, since May 2014, and is also part of Shopify's resiliency tooling.

The core VM and compiler has been ported and tested. The compiler is able to correctly process all Lua source files from the [Lua test suite](http://www.lua.org/tests/). The VM has been tested to correctly execute over a third of the Lua test cases.

Most core Lua libraries are at least partially implemented. Prominent exceptions are regular expressions, coroutines and `string.dump`.

Weak reference tables are not and will not be supported. go-lua uses the Go heap for Lua objects, and Go does not support weak references.

Benchmarks
----------

Benchmark results shown here are taken from a Mid 2012 MacBook Pro Retina with a 2.6 GHz Core i7 CPU running OS X 10.10.2, go 1.4.2 and Lua 5.2.2.

The Fibonacci function can be written a few different ways to evaluate different performance characteristics of a language interpreter. The simplest way is as a recursive function:
```lua
  function fib(n)
    if n == 0 then
      return 0
    elseif n == 1 then
      return 1
    end
    return fib(n-1) + fib(n-2)
  end
```

This exercises the call stack implementation. When computing `fib(35)`, go-lua is about 6x slower than the C Lua interpreter. [Gopher-lua](https://github.com/yuin/gopher-lua) is about 20% faster than go-lua. Much of the performance difference between go-lua and gopher-lua comes from the inclusion of debug hooks in go-lua. The remainder is due to the call stack implementation - go-lua heap-allocates Lua stack frames with a separately allocated variant struct, as outlined above. Although it caches recently used stack frames, it is outperformed by the simpler statically allocated call stacks in gopher-lua.
```
  $ time lua fibr.lua
  real  0m2.807s
  user  0m2.795s
  sys   0m0.006s
  
  $ time glua fibr.lua
  real  0m14.528s
  user  0m14.513s
  sys   0m0.031s
  
  $ time go-lua fibr.lua
  real  0m17.411s
  user  0m17.514s
  sys   0m1.287s
```

The recursive Fibonacci function can be transformed into a tail-recursive variant:
```lua
  function fibt(n0, n1, c)
    if c == 0 then
      return n0
    else if c == 1 then
      return n1
    end
    return fibt(n1, n0+n1, c-1)
  end
  
  function fib(n)
    fibt(0, 1, n)
  end
```

The Lua interpreter detects and optimizes tail calls. This exhibits similar relative performance between the 3 interpreters, though gopher-lua edges ahead a little due to its simpler stack model and reduced bookkeeping.
```
  $ time lua fibt.lua
  real  0m0.099s
  user  0m0.096s
  sys   0m0.002s

  $ time glua fibt.lua
  real  0m0.489s
  user  0m0.484s
  sys   0m0.005s

  $ time go-lua fibt.lua
  real  0m0.607s
  user  0m0.610s
  sys   0m0.068s
```

Finally, we can write an explicitly iterative implementation:
```lua
  function fib(n)
    if n == 0 then
      return 0
    else if n == 1 then
      return 1
    end
    local n0, n1 = 0, 1
    for i = n, 2, -1 do
      local tmp = n0 + n1
      n0 = n1
      n1 = tmp
    end
    return n1
  end
```

This exercises more of the bytecode interpreter’s inner loop. Here we see the performance impact of Go’s `switch` implementation. Both go-lua and gopher-lua are an order of magnitude slower than the C Lua interpreter.
```
  $ time lua fibi.lua
  real  0m0.023s
  user  0m0.020s
  sys   0m0.003s

  $ time glua fibi.lua
  real  0m0.242s
  user  0m0.235s
  sys   0m0.005s

  $ time go-lua fibi.lua
  real  0m0.242s
  user  0m0.240s
  sys   0m0.028s
```

License
-------

go-lua is licensed under the [MIT license](https://github.com/riadafridishibly/go-lua/blob/master/LICENSE.md).
