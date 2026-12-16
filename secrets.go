package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

const (
	securityPath = "/usr/bin/security"
	releaseToken = "RELEASE_PLEASE_TOKEN"
	tapToken     = "HOMEBREW_TAP_TOKEN"
)

func manageSecrets(args []string, security string, in io.Reader, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 {
		return fmt.Errorf("expected secrets <set|status|remove> [TOKEN]")
	}
	names := []string{releaseToken, tapToken}
	if len(args) == 2 {
		if args[1] != releaseToken && args[1] != tapToken {
			return fmt.Errorf("expected %s or %s", releaseToken, tapToken)
		}
		names = args[1:]
	}
	if _, err := os.Stat(security); err != nil {
		return fmt.Errorf("secrets requires macOS Keychain: %w", err)
	}
	action := args[0]
	if action == "remove" {
		if _, err := fmt.Fprintf(out, "Remove %s from the local Keychain? [y/N] ", strings.Join(names, " and ")); err != nil {
			return err
		}
		answer, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && err != io.EOF {
			return err
		}
		if !strings.EqualFold(strings.TrimSpace(answer), "y") {
			_, err := fmt.Fprintln(out, "Cancelled")
			return err
		}
	}
	for _, name := range names {
		var cmd *exec.Cmd
		var result string
		switch action {
		case "set":
			if _, err := fmt.Fprintln(out, "Set", name); err != nil {
				return err
			}
			// A trailing -w asks security to prompt without echoing the password.
			cmd = exec.Command(security, "add-generic-password", "-s", "tachyon", "-a", name, "-U", "-w")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, os.Stderr
			result = "saved"
		case "status":
			// Without -w, security checks metadata only. Discard its output.
			cmd = exec.Command(security, "find-generic-password", "-s", "tachyon", "-a", name)
			result = "present"
		case "remove":
			cmd = exec.Command(security, "delete-generic-password", "-s", "tachyon", "-a", name)
			result = "removed"
		default:
			return fmt.Errorf("expected secrets <set|status|remove> [TOKEN]")
		}
		if err := cmd.Run(); err != nil {
			// security returns the low byte of errSecItemNotFound (-25300).
			var exit *exec.ExitError
			if action == "set" || !errors.As(err, &exit) || exit.ExitCode() != 44 {
				return fmt.Errorf("keychain %s %s: %w", action, name, err)
			}
			result = "missing"
		}
		if _, err := fmt.Fprintf(out, "%s: %s\n", name, result); err != nil {
			return err
		}
	}
	return nil
}
