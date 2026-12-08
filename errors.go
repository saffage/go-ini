package ini

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
)

// ErrUnknownSection is wrapped by a [ValueError] when the input contains
// a section that has no counterpart in the target value.
var ErrUnknownSection = errors.New("unknown section")

type Position struct {
	Line   int // Line number (1-based).
	Column int // Rune index in the line (1-based).
	Offset int // Offset in the input buffer.
}

func (info Position) prefix() string {
	if info.Line == 0 {
		return ""
	}
	return fmt.Sprintf("%d:%d: ", info.Line, info.Column)
}

// SyntaxError is returned when the input is not a valid INI file.
type SyntaxError struct {
	Message string // Human-readable description (e.g. "expected '=', found '@'").
	Data    string // The offending piece of input, empty at the end of input.
	Position
}

func (err *SyntaxError) Error() string {
	return "ini: " + err.prefix() + err.Message
}

// ValueError is returned when the input is a valid INI file but it
// does not fit into the target value
// (e.g. a value cannot be parsed as the field type or a section is unknown).
type ValueError struct {
	Err     error        // Wrapped error, never nil.
	Type    reflect.Type // Target type, nil if the error is not about a value.
	Section string       // Empty if the value is decoded outside of a section.
	Key     string       // Empty if the error relates to the whole section.
	Value   string       // The value that could not be decoded.
	Position
}

func (err *ValueError) Error() string {
	if err.Key == "" {
		return fmt.Sprintf("ini: %s%s %q", err.prefix(), err.Err, err.Section)
	}
	name := err.Key
	if err.Section != "" {
		name = err.Section + "." + err.Key
	}
	if err.Type == nil {
		return fmt.Sprintf("ini: %s%s: %s", err.prefix(), name, err.Err)
	}
	return fmt.Sprintf(
		"ini: %s%s: cannot parse %q as %s: %s",
		err.prefix(),
		name,
		err.Value,
		err.Type,
		err.Err,
	)
}

func (err *ValueError) Unwrap() error {
	return err.Err
}

// TypeError is returned when a Go value cannot be encoded or decoded
// because of its type. It does not depend on the input.
type TypeError struct {
	Type   reflect.Type // May be nil.
	Field  string       // Struct field (e.g. "Config.Name"), may be empty.
	Reason string
}

func (err *TypeError) Error() string {
	switch {
	case err.Field != "" && err.Type != nil:
		return fmt.Sprintf("ini: field %s (%s): %s", err.Field, err.Type, err.Reason)
	case err.Field != "":
		return fmt.Sprintf("ini: field %s: %s", err.Field, err.Reason)
	case err.Type != nil:
		return fmt.Sprintf("ini: type %s: %s", err.Type, err.Reason)
	default:
		return "ini: " + err.Reason
	}
}

// newParseError creates a [ValueError] for a value that cannot be parsed
// as the type of v.
func newParseError(str string, v reflect.Value, err error) error {
	// strconv errors repeat the function name and the input,
	// which are already known.
	if numErr, ok := errors.AsType[*strconv.NumError](err); ok {
		err = numErr.Err
	}
	return &ValueError{Err: err, Value: str, Type: v.Type()}
}

func wrapValueError(section, key string, err error) error {
	if _, ok := errors.AsType[*TypeError](err); ok {
		return err
	}
	valueErr, ok := errors.AsType[*ValueError](err)
	if !ok {
		valueErr = &ValueError{Err: err}
	}
	valueErr.Section = section
	valueErr.Key = key
	return valueErr
}

// quoteInput formats a piece of input for an error message.
func quoteInput(s string) string {
	if strconv.CanBackquote(s) {
		return "`" + s + "`"
	}
	return strconv.Quote(s)
}
