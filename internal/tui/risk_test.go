package tui_test

import (
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func TestRiskMarkersShowInTreeAndCodeHeaderButDoNotReorder(t *testing.T) {
	h := apptest.New(t, apptest.PR{
		Number: 9, Title: "Login",
		Base: map[string]string{"auth/login.go": "package auth\n\nfunc a() {}\n", "util/u.go": "package util\n\nfunc b() {}\n\nfunc c() {}\n"},
		Head: map[string]string{"auth/login.go": "package auth\n\nfunc a() { _ = 1 }\n", "util/u.go": "package util\n\nfunc b() { _ = 1 }\n\nfunc c() {\n\t_ = 1\n\t_ = 2\n}\n"},
	})
	s := h.Open("9", 100, 30)
	expect(t, s.Frame(), []string{"▾ util  2", "▸ auth  1 ▲ risk"}, []string{"util  2 ▲"})
	s.Keys("j", "j", "j", "l", "l")
	expect(t, s.Frame(), []string{"a ▲", "a  auth/login.go · modified ▲ auth"}, nil)
}
