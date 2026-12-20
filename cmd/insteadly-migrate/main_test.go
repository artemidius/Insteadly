package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseArgsRequiresExactlyOneAction(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"--check", "--apply"},
		{"--clean-store", "--check"},
		{"--unknown"},
		{"--check", "extra"},
	} {
		if _, err := parseArgs(args); err == nil {
			t.Errorf("parseArgs(%v) was accepted", args)
		}
	}
	for _, tc := range []struct {
		args []string
		want options
	}{
		{args: []string{"--check"}, want: options{check: true}},
		{args: []string{"--clean-store"}, want: options{cleanStore: true}},
		{args: []string{"--apply"}, want: options{apply: true}},
	} {
		got, err := parseArgs(tc.args)
		if err != nil {
			t.Fatalf("parseArgs(%v): %v", tc.args, err)
		}
		if got != tc.want {
			t.Errorf("parseArgs(%v) = %+v, want %+v", tc.args, got, tc.want)
		}
	}
}

func TestRunRefusesNonPostgresStoreWithoutMutating(t *testing.T) {
	t.Setenv("INSTEADLY_STORAGE_PROVIDER", "local")
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", t.TempDir())
	for _, args := range [][]string{{"--check"}, {"--clean-store"}, {"--apply"}} {
		var out, errBuf bytes.Buffer
		err := run(args, &out, &errBuf)
		if err == nil || !strings.Contains(err.Error(), "requires storage.provider=postgres") {
			t.Errorf("run(%v) error = %v", args, err)
		}
		if out.Len() != 0 {
			t.Errorf("run(%v) wrote output before refusing: %s", args, out.String())
		}
	}
}

func TestVersionListAndSubsetHelpers(t *testing.T) {
	if got := versionList(nil); got != "none" {
		t.Fatalf("versionList(nil) = %q", got)
	}
	if got := versionList([]int{1, 2, 4}); got != "1,2,4" {
		t.Fatalf("versionList = %q", got)
	}
	if !sameVersions([]int{1, 2}, []int{1, 2}) || sameVersions([]int{1}, []int{1, 2}) {
		t.Fatal("sameVersions mismatch")
	}
	if !isSubset([]int{1, 2}, []int{1, 2, 4}) || isSubset([]int{1, 3}, []int{1, 2, 4}) {
		t.Fatal("isSubset mismatch")
	}
}
