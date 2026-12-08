package ini

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Unmarshaler interface can be implemented to customize an INI tree
// while decoding.
//
// Note that it is not possible to implement Unmarshaler and
// [SectionUnmarshaler] for the same type simultaneously.
type Unmarshaler interface {
	UnmarshalINI([]Section) error
}

// SectionUnmarshaler interface can be implemented to customize an INI tree
// while decoding a section.
//
// Note that it is not possible to implement [Unmarshaler] and
// SectionUnmarshaler for the same type simultaneously.
type SectionUnmarshaler interface {
	UnmarshalINI(Section) error
}

// Unmarshal deserializes an INI file into a Go value.
//
// Unmarshal supports tags for structure fields, more information can be found
// in the [SectionsOf] function documentation.
func Unmarshal(data []byte, value any) error {
	r := bytes.NewReader(data)
	d := Decoder{}
	d.Reset(r)
	return d.Decode(value)
}

// Decoder reads and decodes an INI file from the specified input.
type Decoder struct {
	r io.Reader
	scanner
}

// NewDecoder creates a new [Decoder] that reads from r.
func NewDecoder(r io.Reader) *Decoder {
	return &Decoder{r: r}
}

// Reset resets the decoder to read from w, keeping all of its settings.
func (d *Decoder) Reset(r io.Reader) *Decoder {
	d.r = r
	return d
}

// Decode deserializes an INI file into a Go value.
//
// More information can be found in the [Unmarshal] function documentation.
func (d *Decoder) Decode(value any) error {
	sections, err := SectionsOf(value)
	if err != nil {
		return err
	}

	b, err := io.ReadAll(d.r)
	if err != nil {
		return err
	}

	d.init(b)
	return d.scan(sections)
}

func (d *Decoder) scan(sections []Section) error {
	currentSection := (*Section)(nil)

	for {
		d.skipSpaces()

		if d.eof() {
			return nil
		}

		char := d.peek()

		switch {
		case isNewlineChar(char):
			d.handleNewline()
			continue

		case isNameChar(char):
			keyPos := d.position()
			fieldName := d.name()

			if !d.consume('=') {
				return d.errUnexpected("'='")
			}

			d.skipSpaces()
			valuePos := d.position()
			value, err := d.value()
			if err != nil {
				return err
			}

			if currentSection == nil {
				return &SyntaxError{
					Message:  fmt.Sprintf("key `%s` outside of section", fieldName),
					Data:     fieldName,
					Position: keyPos,
				}
			}

			if field, present := currentSection.Field(fieldName); present {
				value = strings.TrimSpace(value)
				if err := decode(value, field.Value); err != nil {
					return wrapValueError(
						currentSection.Name,
						fieldName,
						value,
						err,
						valuePos,
					)
				}
			}

		case char == '[':
			d.advance()
			d.skipSpaces()
			namePos := d.position()
			sectionName := d.name()
			if sectionName == "" {
				return d.errUnexpected("section name")
			}
			if !d.consume(']') {
				return d.errUnexpected("']'")
			}
			if currentSection = findSection(sections, sectionName); currentSection == nil {
				return &ValueError{
					Section:  sectionName,
					Err:      ErrUnknownSection,
					Position: namePos,
				}
			}

		case char == '#', char == ';':
			d.takeUntil(isNewlineChar)

		default:
			return d.errUnexpected("")
		}

		if !d.eof() && !d.handleNewline() {
			return d.errUnexpected("newline")
		}
	}
}

func (d *Decoder) skipSpaces() {
	d.takeWhile(func(char byte) bool { return char == ' ' })
}

func (d *Decoder) name() string {
	d.skipSpaces()
	// // Go identifiers can't start with a digit so it's also not a valid INI key.
	// if !isNameChar(d.peek()) {
	// 	return ""
	// }
	name := d.takeWhile(isNameCharOrDigit)
	d.skipSpaces()
	return name
}

func (d *Decoder) value() (string, error) {
	d.skipSpaces()

	value := strings.Builder{}

	switch {
	case d.peek() == '\'':
		d.advance()
		s, err := d.take(d.takeStringChar)
		if err != nil {
			return "", err
		}
		value.WriteString(s)
		d.advance()

	case d.peek() == '"':
		d.advance()
		value.WriteString(d.takeUntil(func(char byte) bool {
			return char == '"'
		}))
		d.advance()

	case isSign(d.peek()) && isNameCharOrDigit(d.lookAhead(1)):
		value.WriteByte(d.advance())
		// "-inf"
		if isNameChar(d.peek()) {
			value.WriteString(d.takeWhile(isNameCharOrDigit))
			break
		}
		fallthrough

	case isDigit(d.peek()):
		value.WriteString(d.takeWhile(isDigit))
		if d.consume('.') {
			value.WriteByte('.')
			value.WriteString(d.takeWhile(isDigit))
		}

	case isNameChar(d.peek()):
		value.WriteString(d.takeWhile(isNameCharOrDigit))

	case d.eof() || isNewlineChar(d.peek()):
		// Empty value.

	default:
		return "", d.errUnexpected("value")
	}

	d.skipSpaces()

	if d.consume(',') {
		v, err := d.value()
		if err != nil {
			return "", err
		}
		value.WriteByte(',')
		value.WriteString(v)
	}

	if d.consume(';') {
		d.takeUntil(isNewlineChar)
	}

	return value.String(), nil
}

func (d *Decoder) takeStringChar() ([]byte, error) {
	char := d.peek()

	if d.eof() || char == '\'' || isNewlineChar(char) {
		return nil, stop
	}

	escPos := d.position()
	if !d.consume('\\') {
		return []byte{d.advance()}, nil
	}

	switch esc := d.advance(); esc {
	case '\r':
		d.consume('\n')
		fallthrough

	case '\n':
		fallthrough

	case 'n':
		return []byte{'\n'}, nil

	case 'r':
		return []byte{'\r'}, nil

	case 't':
		return []byte{'\t'}, nil

	case '\\':
		return []byte{'\\'}, nil

	case '\'':
		return []byte{'\''}, nil

	case '"':
		return []byte{'"'}, nil

	case 'x':
		bytes := [2]byte{}
		decoded := [1]byte{}
		if !isHexDigit(d.peek()) || !isHexDigit(d.lookAhead(1)) {
			n := 0
			if isHexDigit(d.peek()) {
				n = 1
			}
			data := `\x` + string(d.buf[d.bufPos:d.bufPos+n])
			return nil, &SyntaxError{
				Message:  "invalid escape sequence " + quoteInput(data) + " (expected two hex digits)",
				Data:     data,
				Position: escPos,
			}
		}
		bytes[0] = d.advance()
		bytes[1] = d.advance()
		_, err := hex.Decode(decoded[:], bytes[:])
		if err != nil {
			panic(err)
		}
		return decoded[:], nil

	default:
		data := `\` + string(esc)
		return nil, &SyntaxError{
			Message:  "invalid escape sequence " + quoteInput(data),
			Data:     data,
			Position: escPos,
		}
	}
}

func (d *Decoder) position() Position {
	return Position{
		Line:   int(d.lineNum),
		Column: d.column(),
		Offset: d.bufPos,
	}
}

// errUnexpected reports the character at the current position.
// If expected is not empty, it is mentioned in the message.
func (d *Decoder) errUnexpected(expected string) error {
	var (
		found   = "end of input"
		data    = ""
		message = ""
	)
	if r, size := utf8.DecodeRune(d.buf[d.bufPos:]); size > 0 {
		data = string(d.buf[d.bufPos : d.bufPos+size])
		if r == utf8.RuneError && size == 1 {
			found = fmt.Sprintf("byte 0x%02X", data[0])
		} else {
			found = strconv.QuoteRune(r)
		}
	}
	if expected != "" {
		message = fmt.Sprintf("expected %s, found %s", expected, found)
	} else {
		message = "unexpected " + found
	}
	return &SyntaxError{Message: message, Data: data, Position: d.position()}
}

func findSection(sections []Section, name string) *Section {
	for i, section := range sections {
		if section.Name == name {
			return &sections[i]
		}
	}
	return nil
}

func decode(str string, v reflect.Value) error {
	if !v.IsValid() || len(str) == 0 {
		return nil
	}

	if !v.CanSet() {
		return &TypeError{Type: v.Type(), Reason: "cannot be set"}
	}

	switch v.Kind() {
	case reflect.Bool:
		x, err := strconv.ParseBool(str)
		if err != nil {
			return newParseError(str, v, err)
		}
		v.SetBool(x)

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		x, err := strconv.ParseInt(str, 10, v.Type().Bits())
		if err != nil {
			return newParseError(str, v, err)
		}
		v.SetInt(x)

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		x, err := strconv.ParseUint(strings.TrimPrefix(str, "+"), 10, v.Type().Bits())
		if err != nil {
			return newParseError(str, v, err)
		}
		v.SetUint(x)

	case reflect.Float32, reflect.Float64:
		x, err := strconv.ParseFloat(str, v.Type().Bits())
		if err != nil {
			return newParseError(str, v, err)
		}
		v.SetFloat(x)

	case reflect.Array, reflect.Slice:
		values := strings.Split(str, ",")
		if v.Cap() < len(values) {
			v.Grow(len(values))
			v.SetLen(len(values))
		}
		for i := range len(values) {
			if err := decode(strings.TrimSpace(values[i]), v.Index(i)); err != nil {
				return err
			}
		}

	case reflect.String:
		// String already unquoted.
		v.SetString(str)

	default:
		return &TypeError{Type: v.Type(), Reason: "not supported"}
	}

	return nil
}

func isNameChar(char byte) bool {
	return char >= 'a' && char <= 'z' ||
		char >= 'A' && char <= 'Z' ||
		char == '_'
}

func isDigit(char byte) bool {
	return char >= '0' && char <= '9'
}

func isSign(char byte) bool {
	return char == '-' || char == '+'
}

func isHexDigit(char byte) bool {
	return isDigit(char) ||
		char >= 'a' && char <= 'f' ||
		char >= 'A' && char <= 'F'
}

func isNameCharOrDigit(char byte) bool {
	return isNameChar(char) || isDigit(char)
}

func isNewlineChar(char byte) bool {
	return char == '\n' || char == '\r'
}
