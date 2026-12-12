package analysis_test

import (
	"runtime"
	"sync"
	"testing"
	"unsafe"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// TestEveryTreeSitterObjectIsClosed routes tree-sitter's allocations
// through pinned Go memory so it can count those still live after parsing.
func TestEveryTreeSitterObjectIsClosed(t *testing.T) {
	type block struct {
		buf []byte
		pin runtime.Pinner
	}
	var mu sync.Mutex
	live := map[unsafe.Pointer]*block{}
	alloc := func(size uint) unsafe.Pointer {
		b := &block{buf: make([]byte, max(16, (size+15)&^15))} // 16-aligned, like malloc
		p := unsafe.Pointer(&b.buf[0])
		b.pin.Pin(p)
		mu.Lock()
		live[p] = b
		mu.Unlock()
		return p
	}
	free := func(p unsafe.Pointer) {
		mu.Lock()
		b := live[p]
		delete(live, p)
		mu.Unlock()
		if b != nil {
			b.pin.Unpin()
		}
	}
	realloc := func(p unsafe.Pointer, size uint) unsafe.Pointer {
		q := alloc(size)
		mu.Lock()
		b := live[p]
		mu.Unlock()
		if b != nil {
			copy(unsafe.Slice((*byte)(q), size), b.buf)
			free(p)
		}
		return q
	}
	sitter.SetAllocator(alloc, func(n, size uint) unsafe.Pointer { return alloc(n * size) }, realloc, free)

	base := map[string]string{
		"a.go":  "package a\n\nfunc A() int {\n\treturn 1\n}\n",
		"a.py":  "def a():\n    return 1\n",
		"a.js":  "function a() {\n  return 1;\n}\n",
		"a.ts":  "function a(): number {\n  return 1;\n}\n",
		"a.tsx": "function A() {\n  return <b>1</b>;\n}\n",
	}
	head := map[string]string{}
	for f, src := range base {
		head[f] = src + "\n// more\n"
	}
	diff := gitDiff(t, base, head)
	for range 50 {
		analyzeDiff(t, diff, base, head)
	}

	mu.Lock()
	n := len(live)
	mu.Unlock()
	if n != 0 {
		// The allocator stays installed: C must never free this Go memory.
		t.Fatalf("%d tree-sitter allocations still live after parsing", n)
	}
	sitter.SetAllocator(nil, nil, nil, nil)
}
