//go:build windows && (amd64 || arm64)

package main

import (
	"testing"
	"unsafe"
)

func TestVariantLayout(t *testing.T) {
	var v variant
	if unsafe.Sizeof(v) != 24 || unsafe.Offsetof(v.val) != 8 {
		t.Fatalf("VARIANT size %d, value offset %d; want 24 and 8", unsafe.Sizeof(v), unsafe.Offsetof(v.val))
	}
}
