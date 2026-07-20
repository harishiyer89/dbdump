package config

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// passwordEnvVar is checked before ever prompting -- lets automation
// inject a secret without it ever appearing as a command-line argument
// (visible to any user on the box via `ps`) or in shell history.
const passwordEnvVar = "DBDR_PASSWORD"

// ResolvePassword resolves the connection password without a --password
// flag: the DBDR_PASSWORD environment variable, then an interactive
// prompt with echo disabled (if stdin is a terminal), then a single line
// read from stdin (if piped, e.g. `echo "$SECRET" | dbdr ...`) -- in
// that order. There is no way to pass the password as a plain argument.
func ResolvePassword() (string, error) {
	if pw := os.Getenv(passwordEnvVar); pw != "" {
		return pw, nil
	}

	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, "Password: ")
		pw, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", fmt.Errorf("read password: %w", err)
		}
		return string(pw), nil
	}

	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("read password from stdin: %w", err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}
