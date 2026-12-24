// Package passwordinput asks for a password without showing it.
package passwordinput

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// Read asks on a terminal. Otherwise it reads one line, so that a script can
// give the password without an argument that others could see. The bool says
// whether a person typed it.
func Read(input io.Reader, lines *bufio.Reader, output io.Writer, question string) (string, bool, error) {
	if file, ok := input.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		fmt.Fprint(output, question)
		password, err := term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(output)
		if err != nil {
			return "", true, errors.New("the password could not be read")
		}
		return string(password), true, nil
	}
	line, err := lines.ReadString('\n')
	if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
		return "", false, errors.New("the password could not be read")
	}
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), false, nil
}
