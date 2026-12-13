package analysis

import "testing"

// prDiff adds Large (head lines 6-9) after Small; the hunk covers head lines 2-9.
const prDiff = `diff --git a/w/size.go b/w/size.go
--- a/w/size.go
+++ b/w/size.go
@@ -2,4 +2,8 @@

 func Small() int {
 	return 1
 }
+
+func Large() int {
+	return 99
+}
`

func TestSuggestionEligibility(t *testing.T) {
	cases := []struct {
		name, edit string
		want       Suggestion
		why        string
	}{
		{name: "one replaced line inside the hunk", edit: `diff --git a/w/size.go b/w/size.go
--- a/w/size.go
+++ b/w/size.go
@@ -6,4 +6,4 @@

 func Large() int {
-	return 99
+	return 100
 }
`, want: Suggestion{Path: "w/size.go", Line: 8, Text: "\treturn 100\n"}},
		{name: "a range replaced by more lines", edit: `diff --git a/w/size.go b/w/size.go
--- a/w/size.go
+++ b/w/size.go
@@ -6,4 +6,5 @@

-func Large() int {
-	return 99
+// Large is big.
+func Large() int {
+	return 100
 }
`, want: Suggestion{Path: "w/size.go", Start: 7, Line: 8, Text: "// Large is big.\nfunc Large() int {\n\treturn 100\n"}},
		{name: "a pure insertion anchors on the line before", edit: `diff --git a/w/size.go b/w/size.go
--- a/w/size.go
+++ b/w/size.go
@@ -7,3 +7,4 @@
 func Large() int {
+	// big
 	return 99
 }
`, want: Suggestion{Path: "w/size.go", Line: 7, Text: "func Large() int {\n\t// big\n"}},
		{name: "a pure deletion suggests nothing", edit: `diff --git a/w/size.go b/w/size.go
--- a/w/size.go
+++ b/w/size.go
@@ -5,4 +5,3 @@
 }
-
 func Large() int {
 	return 99
`, want: Suggestion{Path: "w/size.go", Line: 6, Text: ""}},
		{name: "two files", why: "it changes 2 files", edit: `diff --git a/w/size.go b/w/size.go
--- a/w/size.go
+++ b/w/size.go
@@ -8 +8 @@
-	return 99
+	return 100
diff --git a/README.md b/README.md
--- a/README.md
+++ b/README.md
@@ -1 +1 @@
-# widgets
+# Widgets
`},
		{name: "changes with a context line between", why: "its changes are not contiguous", edit: `diff --git a/w/size.go b/w/size.go
--- a/w/size.go
+++ b/w/size.go
@@ -6,4 +6,4 @@
-
+// x
 func Large() int {
-	return 99
+	return 100
 }
`},
		{name: "two hunks", why: "its changes are not contiguous", edit: `diff --git a/w/size.go b/w/size.go
--- a/w/size.go
+++ b/w/size.go
@@ -2 +2 @@
-
+// a
@@ -8 +8 @@
-	return 99
+	return 100
`},
		{name: "a line outside the PR's hunk", why: "line 1 of w/size.go is outside the PR's diff", edit: `diff --git a/w/size.go b/w/size.go
--- a/w/size.go
+++ b/w/size.go
@@ -1,2 +1,2 @@
-package w
+package widget

`},
		{name: "built on another change to the file", why: "it builds on another accepted Edit to w/size.go", edit: `diff --git a/w/size.go b/w/size.go
--- a/w/size.go
+++ b/w/size.go
@@ -7,3 +7,3 @@
 func Large() int {
-	return 100
+	return 101
 }
`},
		{name: "a new file", why: "it creates new.go", edit: `diff --git a/new.go b/new.go
new file mode 100644
--- /dev/null
+++ b/new.go
@@ -0,0 +1 @@
+package w
`},
		{name: "a file the PR does not touch", why: "line 1 of other.go is outside the PR's diff", edit: `diff --git a/other.go b/other.go
--- a/other.go
+++ b/other.go
@@ -1 +1 @@
-package w
+package x
`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, why := SuggestionFor(prDiff, c.edit)
			if why != c.why {
				t.Fatalf("why = %q, want %q", why, c.why)
			}
			if got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
