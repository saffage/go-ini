package ini

import (
	"strings"
	"unicode/utf8"
)

var stop stopError

type stopError struct{}

func (stopError) Error() string { return "scanner.stop" }

type scanner struct {
	buf       []byte // Actual data.
	bufPos    int    // Current byte index.
	lineNum   uint32 // Current line number (1-based).
	lineStart int    // Byte index of the start of the current line.
}

func (scan *scanner) init(buffer []byte) {
	*scan = scanner{buf: buffer, lineNum: 1}
}

func (scan *scanner) eof() bool {
	return scan.bufPos >= len(scan.buf)
}

func (scan *scanner) peek() byte {
	return scan.lookAhead(0)
}

func (scan *scanner) lookAhead(offset int) byte {
	if scan.bufPos+offset < len(scan.buf) {
		return scan.buf[scan.bufPos+offset]
	}
	return '\000'
}

func (scan *scanner) advance() (previous byte) {
	if scan.eof() {
		return '\000'
	}
	previous = scan.peek()
	switch previous {
	case '\n', '\r':
		scan.handleNewline()

	default:
		scan.bufPos++
	}
	return previous
}

func (scan *scanner) consume(char byte) bool {
	if scan.peek() == char {
		scan.advance()
		return true
	}
	return false
}

func (scan *scanner) take(f func() ([]byte, error)) (string, error) {
	result := strings.Builder{}
	for scan.bufPos < len(scan.buf) {
		b, err := f()
		result.Write(b)
		if err != nil {
			if err == stop {
				err = nil
			}
			return result.String(), err
		}
	}
	return result.String(), nil
}

func (scan *scanner) takeWhile(f func(byte) bool) string {
	s, _ := scan.take(func() ([]byte, error) {
		if f(scan.peek()) {
			return []byte{scan.advance()}, nil
		}
		return nil, stop
	})
	return s
}

func (scan *scanner) takeUntil(f func(byte) bool) string {
	s, _ := scan.take(func() ([]byte, error) {
		if !f(scan.peek()) {
			return []byte{scan.advance()}, nil
		}
		return nil, stop
	})
	return s
}

// column returns the 1-based column of the current position in runes.
func (scan *scanner) column() int {
	return utf8.RuneCount(scan.buf[scan.lineStart:scan.bufPos]) + 1
}

// Handles a new line character to update internal data.
// Must be called for every line in the buffer.
func (scan *scanner) handleNewline() (wasNewline bool) {
	if scan.peek() == '\r' {
		scan.bufPos++
		wasNewline = true
	}
	if scan.peek() == '\n' {
		scan.bufPos++
		wasNewline = true
	}
	if wasNewline {
		scan.lineStart = scan.bufPos
		scan.lineNum++
	}
	return wasNewline
}
