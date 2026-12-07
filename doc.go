// Package ini provides encoding\decoding for INI file type.
//
// Only a certain set of data types can be used for the value,
// as the INI format is very limited.
//
// # Allowed types
//
// Value must be one of:
//   - [Marshaler]
//   - struct
//   - map[string]
//   - []Section
//
// Section must be one of:
//   - [SectionMarshaler]
//   - struct
//   - map[string]
//   - []Field
//
// Field must be one of:
//   - [ValueMarshaler]
//   - [encoding.TextMarshaler]
//   - int*
//   - uint*
//   - float*
//   - bool
//   - string
//   - []Field
//   - [N]Field
//
// # Struct tags
//
// This package supports tags for struct fields, for example:
//
//	`ini:"[key]{,flag}"`
//
// Fields with the key "-" are ignored. Unexported fields are always skipped
// regardless of the key specified.
//
// Every flag must be prefixed with a comma.
//
// The following flags are currently supported:
//
//   - inline – inline all fields\values into the current section.
//     The type of this field must be Section.
//
//   - omitempty – skip the field if it has a zero value.
//
//   - comment – prefix the field while encoding.
//
//   - case:VALUE – when unmarshaling, this flag specifies how to match names.
//     The 'ignore' value specifies that matching is case-insensitive where
//     dashes and underscores are also ignored. If multiple fields match,
//     the first declared field in breadth-first order takes precedence.
//     The 'strict' value specifies that matching is case-sensitive.
package ini
