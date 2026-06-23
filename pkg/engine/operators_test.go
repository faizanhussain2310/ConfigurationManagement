package engine

import (
	"sync"
	"testing"
)

func TestNumericCompareTypeMismatchFailsSafe(t *testing.T) {
	cases := []struct {
		op    string
		field any
		cond  any
		want  bool
	}{
		{"gte", "unknown", 18, false}, // string field vs numeric cond → must NOT pass
		{"gt", "unknown", 18, false},
		{"lte", "unknown", 18, false},
		{"lt", "unknown", 18, false},
		{"gte", 20, 18, true},  // valid numeric still works
		{"lte", 10, 18, true},
		{"gt", 20.0, 18.0, true},
	}
	for _, c := range cases {
		got := EvalOperator(c.op, c.field, c.cond, "rule1")
		if got != c.want {
			t.Errorf("EvalOperator(%s, %v, %v) = %v, want %v", c.op, c.field, c.cond, got, c.want)
		}
	}
}

func TestNumericCompareReturnsOk(t *testing.T) {
	if _, ok := evalNumericCompare("x", 1); ok {
		t.Error("non-numeric field must return ok=false")
	}
	cmp, ok := evalNumericCompare(5, 3)
	if !ok || cmp != 1 {
		t.Errorf("evalNumericCompare(5,3) = (%d,%v), want (1,true)", cmp, ok)
	}
}

func TestGetCompiledRegexConcurrent(t *testing.T) {
	ClearRegexCache()
	const pattern = "^[a-z]+[0-9]{3}$"
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			re, err := getCompiledRegex(pattern)
			if err != nil || re == nil {
				t.Errorf("compile failed: %v", err)
			}
		}()
	}
	wg.Wait()
	// Run with -race to catch the data race this guards against.
}
