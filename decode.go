package ini

import (
	"bytes"
	"encoding/hex"
	"errors"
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

			items, err := d.value()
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
				if err := decodeItems(items, field.Value); err != nil {
					return wrapValueError(currentSection.Name, fieldName, err)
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

// valueItem is a single element of a comma-separated value.
type valueItem struct {
	text string
	pos  Position
}

// value reads a comma-separated list of values up to the end of the line.
// An empty value is returned as a single empty item.
func (d *Decoder) value() ([]valueItem, error) {
	var items []valueItem
	for {
		d.skipSpaces()
		pos := d.position()
		text, err := d.valueItem()
		if err != nil {
			return nil, err
		}
		items = append(items, valueItem{text: text, pos: pos})
		d.skipSpaces()
		if !d.consume(',') {
			break
		}
	}
	if d.consume(';') {
		d.takeUntil(isNewlineChar)
	}
	return items, nil
}

// valueItem reads a single value: a quoted string, a number or a word.
func (d *Decoder) valueItem() (string, error) {
	switch {
	case d.peek() == '\'':
		return d.quoted('\'', d.takeStringChar)

	case d.peek() == '"':
		return d.quoted('"', d.takeStringCharRaw)

	case isSign(d.peek()) && isNameCharOrDigit(d.lookAhead(1)):
		sign := string(d.advance())
		// "-inf"
		if isNameChar(d.peek()) {
			return sign + d.takeWhile(isNameCharOrDigit), nil
		}
		return sign + d.number(), nil

	case isDigit(d.peek()):
		return d.number(), nil

	case isNameChar(d.peek()):
		return d.takeWhile(isNameCharOrDigit), nil

	case d.eof() || isNewlineChar(d.peek()) || d.peek() == ',' || d.peek() == ';':
		return "", nil

	default:
		return "", d.errUnexpected("value")
	}
}

func (d *Decoder) number() string {
	n := d.takeWhile(isDigit)
	if d.consume('.') {
		n += "." + d.takeWhile(isDigit)
	}
	return n
}

func (d *Decoder) quoted(quote byte, takeChar func() ([]byte, error)) (string, error) {
	pos := d.position()
	d.advance()
	s, err := d.take(takeChar)
	if err != nil {
		return "", err
	}
	if !d.consume(quote) {
		return "", &SyntaxError{
			Message:  "unterminated string (missing closing " + quoteInput(string(quote)) + ")",
			Data:     string(quote) + s,
			Position: pos,
		}
	}
	return s, nil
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

func (d *Decoder) takeStringCharRaw() ([]byte, error) {
	if char := d.peek(); char == '"' || isNewlineChar(char) {
		return nil, stop
	}
	return []byte{d.advance()}, nil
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
		for i := range values {
			values[i] = strings.TrimSpace(values[i])
		}
		_, err := decodeList(values, v)
		return err

	case reflect.String:
		// String already unquoted.
		v.SetString(str)

	default:
		return &TypeError{Type: v.Type(), Reason: "not supported"}
	}

	return nil
}

func decodeItems(items []valueItem, v reflect.Value) error {
	if !v.IsValid() || len(items) == 1 && items[0].text == "" {
		return nil
	}

	texts := make([]string, len(items))
	for i, item := range items {
		texts[i] = item.text
	}

	if kind := v.Kind(); kind == reflect.Array || kind == reflect.Slice {
		i, err := decodeList(texts, v)
		if err != nil {
			return withItem(err, items[i])
		}
		return nil
	}

	// A list given for a single value is decoded as one string,
	// so "a, b" in a string field becomes "a,b". Not a great solution i know.
	if err := decode(strings.Join(texts, ","), v); err != nil {
		return withItem(err, items[0])
	}
	return nil
}

func decodeList(values []string, v reflect.Value) (int, error) {
	if !v.CanSet() {
		return 0, &TypeError{Type: v.Type(), Reason: "cannot be set"}
	}
	if v.Kind() == reflect.Array {
		if len(values) > v.Len() {
			return v.Len(), &ValueError{
				Err:   fmt.Errorf("too many values (%d), %s holds %d", len(values), v.Type(), v.Len()),
				Value: values[v.Len()],
			}
		}
		v.SetZero()
		// for i := len(values); i < v.Len(); i++ {
		// 	v.Index(i).SetZero()
		// }
	} else {
		v.Set(reflect.MakeSlice(v.Type(), len(values), len(values)))
	}
	for i, value := range values {
		if err := decode(value, v.Index(i)); err != nil {
			return i, err
		}
	}
	return 0, nil
}

func withItem(err error, item valueItem) error {
	if _, ok := errors.AsType[*TypeError](err); ok {
		return err
	}
	valueErr, ok := errors.AsType[*ValueError](err)
	if !ok {
		valueErr = &ValueError{Err: err}
	}
	if valueErr.Value == "" {
		valueErr.Value = item.text
	}
	valueErr.Position = item.pos
	return valueErr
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
