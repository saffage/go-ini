package ini

import (
	"errors"
	"fmt"
	"reflect"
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
	Message string
	Data    string // The offending piece of input.
	Position
}

func (err *SyntaxError) Error() string {
	return fmt.Sprintf("ini: %s%s: %s", err.prefix(), err.Message, err.Data)
}

// ValueError is returned when the input is a valid INI file but it
// does not fit into the target value
// (e.g. a value cannot be parsed as the field type or a section is unknown).
type ValueError struct {
	Err     error  // Wrapped error, never nil.
	Section string // TODO: might be empty
	Key     string // Empty if the error relates to the whole section.
	Value   string
	Position
}

func (err *ValueError) Error() string {
	if err.Key == "" {
		return fmt.Sprintf("ini: %ssection %q: %s", err.prefix(), err.Section, err.Err)
	}
	if err.Section == "" {
		return fmt.Sprintf("ini: %skey %q: %s", err.prefix(), err.Key, err.Err)
	}
	return fmt.Sprintf(
		"ini: %skey %q in section %q: %s",
		err.prefix(),
		err.Key,
		err.Section,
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
	Field  string       // Struct field in the form "Type.Field", may be empty.
	Reason string
}

func (err *TypeError) Error() string {
	msg := err.Reason
	if err.Type != nil {
		msg = fmt.Sprintf("type %s: %s", err.Type, msg)
	}
	if err.Field != "" {
		msg = fmt.Sprintf("field %s: %s", err.Field, msg)
	}
	return fmt.Sprintf("ini: %s", msg)
}

// wrapValueError wraps a decoding error into a [ValueError] unless it is a [TypeError].
func wrapValueError(section, key, value string, err error, info Position) error {
	if _, ok := errors.AsType[*TypeError](err); ok {
		return err
	}
	return &ValueError{
		Section:  section,
		Key:      key,
		Value:    value,
		Err:      err,
		Position: info,
	}
}
