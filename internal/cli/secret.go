package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/term"
)

const (
	// In this mode a terminal sends pasteStart and pasteEnd around a pasted text. Those without it ignore the request.
	markPastes, leavePastes = "\x1b[?2004h", "\x1b[?2004l"
	pasteStart, pasteEnd    = "200~", "201~" // behind "ESC ["

	keyCtrlC     = 0x03
	keyCtrlD     = 0x04
	keyBackspace = 0x08
	keyCtrlU     = 0x15
	keyEscape    = 0x1b
	keyDelete    = 0x7f

	// codeLength is long enough that the end of a pasted line is not the code by chance.
	codeLength = 4
)

// TerminalRawMode returns the [RawMode] of the terminal with the file descriptor fd.
func TerminalRawMode(fd int) RawMode {
	return func() (func() error, error) {
		state, err := term.MakeRaw(fd)
		if err != nil {
			return nil, fmt.Errorf("terminal: %w", err)
		}

		return func() error {
			if err := term.Restore(fd, state); err != nil {
				return fmt.Errorf("terminal: %w", err)
			}

			return nil
		}, nil
	}
}

// Secret shows question and returns the line that is typed or pasted, without white space around it. The line is not
// shown. Secret asks again if it is empty. The terminal is back in its former state when Secret returns.
//
// Nothing of a pasted text is left for the next question, however slowly it arrives. Most terminals mark where it ends,
// so a line break in it does not end the answer, and only the Enter key does. If the terminal has marked nothing, that
// key cannot be told from a line break in the text, not even behind a single word. The user then types a code, which
// the text cannot contain, because it is shown only after the first line. A text of several lines is not used, and
// Secret asks again.
//
// It does not use [term.ReadPassword], which leaves the editing of the line to the system: macOS then takes no line of
// more than 1024 bytes, and a token of Firefly III is longer. In raw mode, Ctrl-C arrives as a character and not as a
// signal.
func (p *Prompt) Secret(ctx context.Context, question string) (string, error) {
	restore, err := p.raw()
	if err != nil {
		return "", fmt.Errorf("hide the input: %w", err)
	}
	fmt.Fprint(p.out, markPastes) // not in the goroutine, which could do it after the end of ctx
	secret, err := wait(ctx, func() (string, error) { return p.askHidden(question) })
	fmt.Fprint(p.out, leavePastes)
	if restoreErr := restore(); restoreErr != nil {
		return "", errors.Join(err, fmt.Errorf("show the input again: %w", restoreErr))
	}
	if err != nil {
		fmt.Fprintln(p.out)

		return "", err
	}

	return secret, nil
}

// askHidden asks until the answer has one line. An empty one is no answer, because more can follow it. The terminal is
// in raw mode, so a new line needs "\r\n".
func (p *Prompt) askHidden(question string) (string, error) {
	for {
		fmt.Fprint(p.out, question)
		line, err := readHidden(p.in)
		if err != nil {
			return "", err
		}
		secret := strings.TrimSpace(string(line.text))
		if secret == "" {
			fmt.Fprint(p.out, "\r\n")

			continue
		}
		complete := !strings.ContainsAny(secret, "\r\n")
		if !line.marked {
			if complete, err = p.confirmEnd(); err != nil {
				return "", err
			}
		}
		if complete {
			fmt.Fprint(p.out, "\r\n")

			return secret, nil
		}
		fmt.Fprint(p.out, "\r\nMore than one line has arrived, so nothing of it is used. "+
			"Copy it again, without line breaks.\r\n")
	}
}

// confirmEnd reads up to the code that it shows. It tells whether nothing else came before the code.
func (p *Prompt) confirmEnd() (bool, error) {
	code := rand.Text()[:codeLength]
	fmt.Fprintf(p.out, "\r\nff3 cannot see whether more follows. Type %s and press Enter: ", code)
	for complete := true; ; complete = false {
		text := ""
		for text == "" { // a line break at the end of the pasted text is no second line
			line, err := readHidden(p.in)
			if err != nil {
				return false, err
			}
			text = strings.ToUpper(strings.TrimSpace(string(line.text)))
		}
		if strings.HasSuffix(text, code) {
			return complete && text == code, nil
		}
		if complete {
			fmt.Fprintf(p.out, "\r\nSomething else has arrived. Type %s and press Enter: ", code)
		}
	}
}

// hiddenLine is what was typed and pasted up to the Enter key.
type hiddenLine struct {
	text []byte
	// pasting tells that the end of a pasted text is still to come, marked that there was a pasted text at all.
	pasting, marked bool
}

// readHidden reads up to the Enter key, one byte at a time: a buffer would swallow what follows.
func readHidden(r io.Reader) (hiddenLine, error) {
	var line hiddenLine
	for {
		key, err := readByte(r)
		switch {
		case err != nil:
			return line, err
		case key == keyEscape:
			sequence, err := readSequence(r)
			if err != nil {
				return line, err
			}
			line.control(sequence)
		case key == keyCtrlC: // also in a pasted text, whose end mark can be lost
			return line, io.EOF
		case line.pasting:
			line.text = append(line.text, key)
		case key == '\r', key == '\n':
			return line, nil
		case key == keyCtrlD:
			return line, io.EOF
		default:
			line.text = edit(line.text, key)
		}
	}
}

// control notes the start or the end of a pasted text. Any other sequence, such as an arrow key, changes nothing.
func (l *hiddenLine) control(sequence string) {
	switch sequence {
	case pasteStart:
		l.pasting, l.marked = true, true
	case pasteEnd:
		l.pasting = false
	default:
	}
}

// edit returns text after a key that is neither Enter nor the end of the input.
func edit(text []byte, key byte) []byte {
	switch {
	case key == keyCtrlU:
		return nil
	case key == keyBackspace, key == keyDelete:
		return text[:max(len(text)-1, 0)]
	case key < ' ':
		return text
	default:
		return append(text, key)
	}
}

// readSequence reads what follows an escape character, such as "[200~", and returns it without the bracket.
func readSequence(r io.Reader) (string, error) {
	var sequence []byte
	for {
		key, err := readByte(r)
		switch {
		case err != nil:
			return "", err
		case key == keyCtrlC:
			return "", io.EOF
		case key == keyEscape: // the start of another sequence
			sequence = nil

			continue
		case len(sequence) == 0 && key != '[': // such as Alt with a letter
			return "", nil
		default: // a part of the sequence
		}
		if sequence = append(sequence, key); len(sequence) > 1 && key >= '@' {
			return string(sequence[1:]), nil
		}
	}
}
