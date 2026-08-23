package lua_test

import (
	"fmt"

	"github.com/riadafridishibly/go-lua"
)

// This example registers a Go function that receives a variable number of numerical
// arguments and returns their average and sum.
func Example_function() {
	average := func(l *lua.State) int {
		n := l.Top() // Number of arguments.
		var sum float64
		for i := 1; i <= n; i++ {
			f, ok := l.ToNumber(i)
			if !ok {
				l.PushString("incorrect argument")
				l.Error()
			}
			sum += f
		}
		l.PushNumber(sum / float64(n)) // First result.
		l.PushNumber(sum)              // Second result.
		return 2                       // Result count.
	}

	l := lua.NewState()
	l.Register("average", average)
	lua.LoadString(l, "avg, sum = average(1, 2, 3, 4)")
	l.Call(0, 0)

	l.Global("avg")
	l.Global("sum")
	avg, _ := l.ToNumber(-2)
	total, _ := l.ToNumber(-1)
	fmt.Println(avg, total)
	// Output: 2.5 10
}
