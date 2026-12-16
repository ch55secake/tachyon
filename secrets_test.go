package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManageSecrets(t *testing.T) {
	dir := t.TempDir()
	security := filepath.Join(dir, "security")
	t.Setenv("STORE", dir)
	const stub = `#!/bin/sh
test "$2 $3 $4" = "-s tachyon -a" || exit 1
item="$STORE/$5"
case "$1" in
  add-generic-password)
    test "$6 $7" = "-U -w" && test "$#" = 7 || exit 1
    touch "$item" ;;
  find-generic-password)
    test "$#" = 5 || exit 1
    test -e "$item" || exit 44
    echo "private metadata" ;;
  delete-generic-password)
    test -e "$item" || exit 44
    rm "$item" ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(security, []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	call := func(input string, args ...string) string {
		t.Helper()
		var out strings.Builder
		if err := manageSecrets(args, security, strings.NewReader(input), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	call("", "set")
	call("\n", "remove")
	if got := call("", "status"); got != "RELEASE_PLEASE_TOKEN: present\nHOMEBREW_TAP_TOKEN: present\n" {
		t.Fatal(got)
	}
	call("y\n", "remove", tapToken)
	if got := call("", "status"); got != "RELEASE_PLEASE_TOKEN: present\nHOMEBREW_TAP_TOKEN: missing\n" {
		t.Fatal(got)
	}
	call("y\n", "remove")
	if got := call("", "status", releaseToken); got != "RELEASE_PLEASE_TOKEN: missing\n" {
		t.Fatal(got)
	}
}
